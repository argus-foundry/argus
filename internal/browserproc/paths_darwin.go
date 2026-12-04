package browserproc

import (
	"bytes"
	"context"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

type darwinPathAPI struct {
	executable func(int32, *byte, uint32) int32
	info       func(int32, int32, uint64, *byte, int32) int32
}

var loadDarwinPaths = sync.OnceValues(func() (darwinPathAPI, error) {
	handle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return darwinPathAPI{}, ErrOwnedInspection
	}
	var api darwinPathAPI
	pathSymbol, err := purego.Dlsym(handle, "proc_pidpath")
	if err != nil {
		_ = purego.Dlclose(handle)
		return darwinPathAPI{}, ErrOwnedInspection
	}
	infoSymbol, err := purego.Dlsym(handle, "proc_pidinfo")
	if err != nil {
		_ = purego.Dlclose(handle)
		return darwinPathAPI{}, ErrOwnedInspection
	}
	// Keep this process-wide handle open while the registered functions exist.
	purego.RegisterFunc(&api.executable, pathSymbol)
	purego.RegisterFunc(&api.info, infoSymbol)
	return api, nil
})

// gopsutil's Darwin path APIs pass stack buffers as uintptr through ordinary Go
// calls. Stack growth can relocate those buffers before libproc writes to them,
// returning an empty path with no error. Typed pointers and pinned storage keep
// the destination stable for the entire foreign call.
func readDarwinPath(ctx context.Context, pid int32, cwd bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	api, err := loadDarwinPaths()
	if err != nil {
		return "", err
	}
	size, offset, length := 4096, 0, 4096
	if cwd {
		// Darwin proc_info.h: proc_vnodepathinfo contains two vnode_info_path
		// records, each with a 152-byte vnode_info then a MAXPATHLEN (1024) path.
		// This ABI is identical on supported Darwin arm64 and amd64.
		size, offset, length = 2352, 152, 1024
	}
	buffer := make([]byte, size)
	var pin runtime.Pinner
	pin.Pin(&buffer[0])
	defer pin.Unpin()
	var n int32
	if cwd {
		n = api.info(pid, 9, 0, &buffer[0], 2352)
	} else {
		n = api.executable(pid, &buffer[0], 4096)
	}
	if n <= 0 || (cwd && int(n) != size) {
		return "", ErrOwnedInspection
	}
	path := buffer[offset : offset+length]
	end := bytes.IndexByte(path, 0)
	if end <= 0 {
		return "", ErrOwnedInspection
	}
	return string(path[:end]), nil
}

func (p ownedOSProcess) ExeWithContext(ctx context.Context) (string, error) {
	return readDarwinPath(ctx, p.Pid, false)
}
func (p ownedOSProcess) CwdWithContext(ctx context.Context) (string, error) {
	return readDarwinPath(ctx, p.Pid, true)
}
