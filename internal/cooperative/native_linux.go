//go:build linux

package cooperative

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func localVolume(f *os.File) bool {
	var st syscall.Statfs_t
	if syscall.Fstatfs(int(f.Fd()), &st) != nil {
		return false
	}
	switch uint32(st.Type) {
	case 0xef53, 0x58465342, 0x9123683e, 0x01021994:
		return true
	}
	return false
}
func parentDir(path string) (*os.File, string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, "", os.ErrInvalid
	}
	parts := strings.Split(path[1:], "/")
	dir, e := os.Open("/")
	if e != nil {
		return nil, "", e
	}
	fail := func(e error) (*os.File, string, error) { dir.Close(); return nil, "", e }
	for _, v := range parts[:len(parts)-1] {
		if v == "" || v == "." || v == ".." {
			return fail(os.ErrInvalid)
		}
		f, e := openMemberAt(int(dir.Fd()), v, syscall.O_RDONLY|syscall.O_DIRECTORY)
		if e != nil {
			return fail(e)
		}
		dir.Close()
		dir = f.file
	}
	return dir, parts[len(parts)-1], nil
}
func probeNew(path string) error {
	d, n, e := parentDir(path)
	if e != nil {
		return e
	}
	defer d.Close()
	if !localVolume(d) {
		return os.ErrPermission
	}
	_, st, e := isolatedPhysical(d)
	if e != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0022 != 0 {
		return os.ErrPermission
	}
	p, e := openMemberAt(int(d.Fd()), n, linuxPathOnly)
	if e == nil {
		p.file.Close()
		return os.ErrExist
	}
	if !errors.Is(e, syscall.ENOENT) {
		return e
	}
	return nil
}
func rootDir(path string, create bool) (*os.File, error) {
	d, n, e := parentDir(path)
	if e != nil {
		return nil, e
	}
	defer d.Close()
	if !localVolume(d) {
		return nil, os.ErrPermission
	}
	if create {
		_, st, e := isolatedPhysical(d)
		if e != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0022 != 0 {
			return nil, os.ErrPermission
		}
		if e = syscall.Mkdirat(int(d.Fd()), n, 0700); e != nil {
			return nil, e
		}
	}
	v, e := openMemberAt(int(d.Fd()), n, syscall.O_RDONLY|syscall.O_DIRECTORY)
	if e != nil {
		return nil, e
	}
	if !ownedMember(v, true) || !localVolume(v.file) {
		v.file.Close()
		return nil, os.ErrPermission
	}
	if create {
		if e = d.Sync(); e != nil {
			v.file.Close()
			return nil, e
		}
	}
	return v.file, nil
}
func subdir(p *os.File, n string) (*os.File, error) {
	if e := syscall.Mkdirat(int(p.Fd()), n, 0700); e != nil {
		return nil, e
	}
	x, e := openMemberAt(int(p.Fd()), n, syscall.O_RDONLY|syscall.O_DIRECTORY)
	if e != nil {
		return nil, e
	}
	if e = p.Sync(); e != nil {
		x.file.Close()
		return nil, e
	}
	return x.file, nil
}
func fileAt(p *os.File, n string, create bool) (*os.File, error) {
	flags := syscall.O_RDONLY
	if create {
		flags = syscall.O_RDWR | syscall.O_CREAT | syscall.O_EXCL
	}
	fd, e := syscall.Openat(int(p.Fd()), n, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), n)
	id, _, e := isolatedPhysical(f)
	if e != nil || !ownedMember(isolatedMember{f, id}, false) {
		f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}
func syncDir(f *os.File) error { return f.Sync() }
func manager(f *os.File, readOnly bool) (*isolatedBegin, error) {
	return openIsolatedBegin(int(f.Fd()), readOnly)
}
