package api

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/cases"
)

// secretBackupSuffix is one trailing marker of a copy of a file: editor and
// backup words, dates and counters, compression and encryption.
var secretBackupSuffix = regexp.MustCompile(`(~|#|[._ -](bk|bak[0-9]*|backup[0-9]*|old|orig|original|save|saved|copy|prev|previous|disabled|swp|swo|tmp|gz|tgz|zip|tar|bz2|xz|zst|gpg|age|enc)|[._ -]\(?[0-9][0-9._t-]*\)?)$`)

// secretDataExtensions are the file types that hold credential values. The
// word rule ignores other types so documents and source code stay readable.
var secretDataExtensions = []string{"", ".json", ".yml", ".yaml", ".toml", ".ini", ".conf", ".cfg", ".env", ".properties", ".xml", ".txt", ".plist", ".csv", ".sh", ".tfvars", ".db", ".sqlite", ".local", ".dev", ".test", ".staging", ".prod", ".production", ".dist"}

// secretDocumentExtensions are documents, images and source files, where a
// secret name in the middle (query.key.ts) says nothing about the content.
var secretDocumentExtensions = []string{".md", ".markdown", ".html", ".htm", ".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rb", ".rs", ".swift", ".java", ".cs", ".c", ".h", ".kt", ".php", ".sql", ".css", ".scss", ".vue", ".snap"}

func localFileSecretPath(path string) bool {
	// The macOS filesystem folds more than ToLower does: a long s opens "s".
	folded := cases.Fold().String(path)
	segments := strings.Split(folded, string(filepath.Separator))
	for i, segment := range segments {
		original := segment
		for {
			shorter := secretBackupSuffix.ReplaceAllString(original, "")
			if shorter == original || shorter == "" {
				break
			}
			original = shorter
		}
		original = strings.TrimPrefix(original, "#")
		if secretName(segment) || secretName(original) || secretStem(segment) || secretWords(original, i == len(segments)-1) {
			return true
		}
	}
	return strings.Contains(filepath.Base(folded), "token")
}

// secretStem matches a secret name followed by further dot suffixes, such as
// secrets.yml.local or server.key.production.
func secretStem(name string) bool {
	if slices.Contains(secretDocumentExtensions, filepath.Ext(name)) {
		return false
	}
	for i := 1; i < len(name); i++ {
		// .env and .git prefixes are handled by the whole name.
		if name[i] == '.' && secretName(name[:i]) {
			return true
		}
	}
	return false
}

// secretName matches the fixed secret names and key file types.
func secretName(name string) bool {
	switch name {
	case ".ssh", ".gnupg", ".aws", ".git", ".npmrc", ".pypirc", ".netrc", ".htpasswd",
		"secrets.yml", "secrets.yaml", "secrets.json", "credentials.json", "auth.json":
		return true
	}
	if strings.HasPrefix(name, ".env") || strings.HasPrefix(name, ".credentials") {
		return true
	}
	switch filepath.Ext(name) {
	case ".pem", ".key", ".p12", ".pfx", ".keystore", ".jks":
		return true
	}
	// Vim swap files gain a leading dot.
	switch strings.TrimSuffix(strings.TrimPrefix(name, "."), ".pub") {
	case "id_rsa", "id_ed25519", "id_ed25519_sk", "id_ecdsa", "id_ecdsa_sk", "id_dsa":
		return true
	}
	return false
}

// secretWords matches variants such as credentials.prod.json, client_secret.json
// or auth.local.json. A name without an extension counts only as a file name,
// so a source directory called "secrets" stays browsable.
func secretWords(name string, final bool) bool {
	name = strings.TrimLeft(name, ".")
	ext := filepath.Ext(name)
	if !slices.Contains(secretDataExtensions, ext) || ext == "" && !final {
		return false
	}
	words := strings.FieldsFunc(strings.TrimSuffix(name, ext), func(r rune) bool {
		return strings.ContainsRune("._- ()", r)
	})
	if len(words) == 0 || slices.ContainsFunc(words, func(word string) bool {
		return word == "example" || word == "sample" || word == "template"
	}) {
		return false
	}
	if ext == ".json" && words[0] == "auth" {
		return true
	}
	return slices.ContainsFunc(words, func(word string) bool {
		// Suffix match covers clientSecret and awscredentials; digits are counters.
		word = strings.TrimRight(word, "0123456789")
		return strings.HasSuffix(word, "credential") || strings.HasSuffix(word, "credentials") ||
			strings.HasSuffix(word, "secret") || strings.HasSuffix(word, "secrets")
	})
}
