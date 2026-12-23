//go:build windows && amd64

package cooperative

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Open every ancestor without FILE_SHARE_DELETE, reject reparse points, and
// create the final directory with a private descriptor AT CREATION only.
func parents(path string) (*os.File, []*os.File, string, error) {
	vol := filepath.VolumeName(path)
	if len(vol) != 2 || vol[1] != ':' || !filepath.IsAbs(path) || filepath.Clean(path) != path || len(path) < 4 {
		return nil, nil, "", os.ErrInvalid
	}
	seg := strings.Split(path[3:], string(filepath.Separator))
	for _, n := range seg {
		if !filepath.IsLocal(n) || n == "" || strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ") || strings.ContainsAny(n, ":/\\") {
			return nil, nil, "", os.ErrInvalid
		}
	}
	name, e := syscall.UTF16PtrFromString(vol + "\\")
	if e != nil {
		return nil, nil, "", e
	}
	h, e := syscall.CreateFile(name, ntDirAccess, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return nil, nil, "", e
	}
	p := os.NewFile(uintptr(h), "volume")
	arr := []*os.File{p}
	for _, n := range seg[:len(seg)-1] {
		ch, e := mWinOpen(p, n, true, ntDirAccess)
		if e != nil {
			closeFiles(arr)
			return nil, nil, "", e
		}
		p = ch.file
		arr = append(arr, p)
	}
	return p, arr, seg[len(seg)-1], nil
}
func closeFiles(a []*os.File) {
	for i := len(a) - 1; i >= 0; i-- {
		a[i].Close()
	}
}
func probeNew(path string) error {
	p, a, n, e := parents(path)
	if e != nil {
		return e
	}
	defer closeFiles(a)
	if !winIsolatedVolume(p) {
		return os.ErrPermission
	}
	x, e := winNativeOpenAt(p, n, ntReadAttributes|ntSynchronize, 0, ntFileOpen)
	if e == nil {
		x.Close()
		return os.ErrExist
	}
	if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	return nil
}
func rootDir(path string, create bool) (*os.File, error) {
	p, a, n, e := parents(path)
	if e != nil {
		return nil, e
	}
	defer closeFiles(a)
	user, e := winIsolatedUser()
	if e != nil || !winIsolatedVolume(p) {
		return nil, os.ErrPermission
	}
	if create {
		t, e := syscall.UTF16PtrFromString("O:" + user + "D:P(A;OICI;FA;;;" + user + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
		if e != nil {
			return nil, e
		}
		var desc uintptr
		proc := wadv.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
		r, _, e := proc.Call(uintptr(unsafe.Pointer(t)), 1, uintptr(unsafe.Pointer(&desc)), 0)
		if r == 0 || desc == 0 {
			return nil, os.ErrPermission
		}
		defer syscall.LocalFree(syscall.Handle(desc))
		name, e := syscall.UTF16PtrFromString(path)
		if e != nil {
			return nil, e
		}
		attrs := syscall.SecurityAttributes{SecurityDescriptor: desc}
		attrs.Length = uint32(unsafe.Sizeof(attrs))
		if e = syscall.CreateDirectory(name, &attrs); e != nil {
			return nil, e
		}
	}
	access := uint32(ntDirAccess)
	if create {
		access |= ntDirAddSubdirectory | 2
	}
	v, e := mWinOpen(p, n, true, access)
	if e != nil {
		return nil, e
	}
	if !winIsolatedACL(v.file, user) {
		v.file.Close()
		return nil, os.ErrPermission
	}
	return v.file, nil
}
func subdir(p *os.File, n string) (*os.File, error) {
	return winNativeOpenAt(p, n, ntDirAccess|ntDirAddSubdirectory|2, ntDirectoryFile, ntFileCreate)
}
func fileAt(p *os.File, n string, create bool) (*os.File, error) {
	disp := uintptr(ntFileOpen)
	acc := uint32(ntFileRead)
	if create {
		disp = ntFileCreate
		acc = ntFileWrite
	}
	f, e := winNativeOpenAt(p, n, acc, ntNonDirectoryFile, disp)
	if e != nil {
		return nil, e
	}
	u, e := winIsolatedUser()
	_, ie := winIsolatedPhysical(f, false)
	if e != nil || ie != nil || !winIsolatedACL(f, u) {
		f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}
func syncDir(*os.File) error { return nil } // File contents are flushed; no Windows power-loss guarantee.
func manager(f *os.File, readOnly bool) (*isolatedBegin, error) {
	return openIsolatedWindows(f, readOnly)
}
