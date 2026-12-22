package api

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/backendkind"
	"github.com/argus-foundry/argus/internal/config"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/skills"
	"github.com/argus-foundry/argus/internal/uxlog"
	"golang.org/x/sys/unix"
)

// LocalFilesBaseURL is the same-origin API prefix given to embedded Decide.
const LocalFilesBaseURL = "/api/local-files"

const (
	localFileMetaPath    = LocalFilesBaseURL + "/meta"
	localFileRawPath     = LocalFilesBaseURL + "/raw"
	localFilePreviewMax  = 25 << 20
	localFileDownloadMax = 200 << 20
	localFileOutside     = "outside the agent's folders"
	localFileSecret      = "secret files are never shown"
	localFileNotRegular  = "not a regular file"
)

var codexImageSession = regexp.MustCompile(`^[[:xdigit:]]{8}(-[[:xdigit:]]{4}){3}-[[:xdigit:]]{12}$`)

type localFileMeta struct {
	Allowed   bool   `json:"allowed"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	MediaType string `json:"media_type"`
	Kind      string `json:"kind"`
	Reason    string `json:"reason"`
	TooLarge  bool   `json:"too_large,omitempty"`
}

// claudeSessionScratchpad matches the start of a path below claude-<uid> that
// is inside Claude Code's session scratchpad.
var claudeSessionScratchpad = regexp.MustCompile(`^s/[0-9]+/scratchpad(/|$)`)

// localFileRoots maps written root spellings to physical directories. Trusted
// base aliases (such as /tmp on macOS) are valid. A task scratch directory,
// worktree, or artifact root cannot itself redirect the scope via a symlink.
//
// requested is the path being opened. Scratchpads are numerous and their ids
// map to no task, so only the one that path names is added as a root.
func localFileRoots(home string, tempDirs []string, uid int, tasks []*model.Task, cfg config.Config, requested string) map[string]string {
	roots := make(map[string]string)
	add := func(base, relative string) {
		if !filepath.IsAbs(base) {
			return
		}
		realBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			return
		}
		written := filepath.Join(base, relative)
		real := filepath.Join(realBase, relative)
		if info, err := os.Lstat(real); err != nil || !info.IsDir() {
			return
		}
		if resolved, err := filepath.EvalSymlinks(real); err == nil && resolved == real {
			roots[written], roots[real] = real, real
		}
	}
	add(home, filepath.Join(".argus", "artifacts"))
	claudeDir := "claude-" + strconv.Itoa(uid)
	requested = filepath.Clean(requested)
	for _, tempDir := range tempDirs {
		realTemp, err := filepath.EvalSymlinks(tempDir)
		if err != nil {
			continue
		}
		for _, base := range []string{tempDir, realTemp} {
			rest, ok := strings.CutPrefix(requested, filepath.Join(base, claudeDir)+"/")
			if match := claudeSessionScratchpad.FindString(rest); ok && match != "" {
				add(tempDir, filepath.Join(claudeDir, match))
			}
		}
	}
	for _, task := range tasks {
		if worktree := filepath.Clean(task.Worktree); filepath.IsAbs(worktree) && worktree != "/" {
			add(filepath.Dir(worktree), filepath.Base(worktree))
			slug := strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
					return r
				}
				return '-'
			}, worktree)
			for _, tempDir := range tempDirs {
				add(tempDir, filepath.Join(claudeDir, slug))
			}
		}
		if codexImageSession.MatchString(task.SessionID) && backendkind.Of(cfg.Backends[task.Backend].Command) == backendkind.Codex {
			source, err := agent.CodexHomeForTask(task, cfg)
			if err != nil {
				continue
			}
			overlay, _ := skills.ArgusCodexHomeFor(source)
			if source == "" {
				source, _ = skills.UserCodexHome()
			}
			imageDir := filepath.Join("generated_images", task.SessionID)
			add(source, imageDir)
			add(overlay, imageDir)
			// An overlay can link generated_images to the configured source.
			// Accept that spelling only when its target is the task's source.
			if expected := roots[filepath.Join(source, imageDir)]; expected != "" && filepath.IsAbs(overlay) {
				alias := filepath.Join(overlay, imageDir)
				if target, err := filepath.EvalSymlinks(alias); err == nil && target == expected {
					roots[alias] = expected
				}
			}
		}
	}
	return roots
}

// localFileRoot selects the most specific root. Containment is on component
// boundaries so, for example, a task named "build" cannot expose "build-old".
func localFileRoot(roots map[string]string, path string) string {
	var longest, physical string
	for written, real := range roots {
		if len(written) > len(longest) && withinLocalFileRoot(path, written) {
			longest, physical = written, real
		}
	}
	return physical
}

func withinLocalFileRoot(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

func localFileSecretPath(path string) bool {
	for segment := range strings.SplitSeq(strings.ToLower(path), string(filepath.Separator)) {
		switch segment {
		case ".ssh", ".gnupg", ".aws", ".git", ".npmrc", ".pypirc", ".netrc", ".htpasswd",
			"secrets.yml", "secrets.yaml", "secrets.json", "credentials.json", "auth.json":
			return true
		}
		if strings.HasPrefix(segment, ".env") || strings.HasPrefix(segment, ".credentials") {
			return true
		}
		switch filepath.Ext(segment) {
		case ".pem", ".key", ".p12", ".pfx", ".keystore", ".jks":
			return true
		}
		switch strings.TrimSuffix(segment, ".pub") {
		case "id_rsa", "id_ed25519", "id_ed25519_sk", "id_ecdsa", "id_ecdsa_sk", "id_dsa":
			return true
		}
	}
	return strings.Contains(strings.ToLower(filepath.Base(path)), "token")
}

// openResolvedLocalFile walks physical components without following symlinks.
// EvalSymlinks alone would let a directory be swapped after the scope check.
// O_NONBLOCK keeps special files from blocking before the mode check.
func openResolvedLocalFile(path string) (*os.File, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	components := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, name := range components {
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
		if i < len(components)-1 {
			flags |= unix.O_DIRECTORY
		}
		next, err := unix.Openat(fd, name, flags, 0)
		_ = unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), path), nil //nolint:gosec // G115: successful Open/Openat return nonnegative descriptors.
}

func resolveLocalFile(path, home string, roots map[string]string) (string, int, string) {
	if strings.HasPrefix(path, "~/") {
		path = home + path[1:]
	}
	if localFileSecretPath(path) {
		return "", http.StatusForbidden, localFileSecret
	}
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", http.StatusForbidden, localFileOutside
	}
	for component := range strings.SplitSeq(path, "/") {
		if component == ".." {
			return "", http.StatusForbidden, localFileOutside
		}
	}
	path = filepath.Clean(path)
	root := localFileRoot(roots, path)
	if root == "" {
		return "", http.StatusForbidden, localFileOutside
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", http.StatusNotFound, "file not found"
		}
		return "", http.StatusForbidden, localFileOutside
	}
	if localFileSecretPath(real) {
		return "", http.StatusForbidden, localFileSecret
	}
	if !withinLocalFileRoot(real, root) {
		return "", http.StatusForbidden, localFileOutside
	}
	return real, http.StatusOK, ""
}

func localFileMedia(name string, file io.ReaderAt) (mediaType, kind string) {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8", "markdown"
	case ".htm", ".html":
		return "text/html; charset=utf-8", "html"
	case ".svg":
		return "image/svg+xml", "image"
	}
	mediaType = mime.TypeByExtension(ext)
	if mediaType == "" {
		var sample [512]byte
		n, _ := file.ReadAt(sample[:], 0)
		mediaType = http.DetectContentType(sample[:n])
	}
	switch {
	case mediaType == "application/pdf":
		kind = "pdf"
	case strings.HasPrefix(mediaType, "image/"):
		kind = "image"
	case strings.HasPrefix(mediaType, "text/html"):
		kind = "html"
	case strings.HasPrefix(mediaType, "text/"),
		strings.HasPrefix(mediaType, "application/json"),
		strings.HasPrefix(mediaType, "application/xml"),
		strings.HasPrefix(mediaType, "application/javascript"):
		kind = "text"
	default:
		kind = "other"
	}
	return mediaType, kind
}

func localFileRoute(path string) bool {
	return path == localFileMetaPath || path == localFileRawPath || path == localFileSessionPath
}

func writeLocalFileError(w http.ResponseWriter, r *http.Request, status int, reason string) {
	uxlog.Log("[local-files] %s %s path=%q denied status=%d reason=%q", r.Method, r.URL.Path, r.URL.Query().Get("path"), status, reason)
	writeJSON(w, status, map[string]string{"reason": reason})
}

func (s *Server) handleLocalFile(w http.ResponseWriter, r *http.Request) {
	home, err := os.UserHomeDir()
	if err != nil {
		writeLocalFileError(w, r, http.StatusInternalServerError, "could not determine agent folders")
		return
	}
	tasks, err := s.db.TasksChecked()
	if err != nil {
		writeLocalFileError(w, r, http.StatusInternalServerError, "could not load agent folders")
		return
	}
	resident, err := s.db.ResidentTask()
	if err != nil {
		writeLocalFileError(w, r, http.StatusInternalServerError, "could not load agent folders")
		return
	}
	if resident != nil {
		tasks = append(tasks, resident)
	}
	path := r.URL.Query().Get("path")
	roots := localFileRoots(home, []string{"/tmp", os.TempDir()}, os.Getuid(), tasks, s.db.Config(), path)
	real, status, reason := resolveLocalFile(path, home, roots)
	if status != http.StatusOK {
		writeLocalFileError(w, r, status, reason)
		return
	}
	file, err := openResolvedLocalFile(real)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			writeLocalFileError(w, r, http.StatusNotFound, "file not found")
		} else {
			writeLocalFileError(w, r, http.StatusForbidden, "file could not be opened")
		}
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeLocalFileError(w, r, http.StatusForbidden, localFileNotRegular)
		return
	}
	// A second name can alias a file outside the scope or the secret rules.
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Nlink != 1 {
		writeLocalFileError(w, r, http.StatusForbidden, localFileNotRegular)
		return
	}

	raw := r.URL.Path == localFileRawPath
	if raw && info.Size() > localFileDownloadMax {
		writeLocalFileError(w, r, http.StatusRequestEntityTooLarge, "file exceeds the 200 MiB download limit")
		return
	}
	name := filepath.Base(real)
	mediaType, kind := localFileMedia(name, file)
	tooLarge := info.Size() > localFilePreviewMax
	if tooLarge {
		kind, reason = "other", "file exceeds the 25 MiB preview limit"
	}
	logReason := reason
	if logReason == "" {
		logReason = "inside an agent folder"
	}
	uxlog.Log("[local-files] %s %s path=%q allowed bytes=%d reason=%q", r.Method, r.URL.Path, path, info.Size(), logReason)
	if !raw {
		writeJSON(w, http.StatusOK, localFileMeta{
			Allowed: true, Path: real, Name: name, Size: info.Size(),
			MediaType: mediaType, Kind: kind, Reason: reason, TooLarge: tooLarge,
		})
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	if mediaType != "application/pdf" {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; frame-ancestors 'self'")
	}
	http.ServeContent(w, r, name, info.ModTime(), io.NewSectionReader(file, 0, info.Size()))
}
