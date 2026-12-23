//go:build linux

package cooperative

import (
	"errors"
	"os"
	"strconv"
	"syscall"
)

const linuxPathOnly = 0x200000 // Linux O_PATH; no device/FIFO I/O in an existence probe.

type isolatedMember struct {
	file *os.File
	id   objectID
}
type isolatedBegin struct {
	root, control, pool, ledger, lock, marker isolatedMember
	authority                                 boundary
	held                                      bool
}

func openMemberAt(fd int, name string, flags int) (isolatedMember, error) {
	raw, e := syscall.Openat(fd, name, flags|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return isolatedMember{}, e
	}
	file := os.NewFile(uintptr(raw), name)
	if file == nil {
		syscall.Close(raw)
		return isolatedMember{}, os.ErrInvalid
	}
	id, _, e := isolatedPhysical(file)
	if e != nil {
		file.Close()
		return isolatedMember{}, e
	}
	return isolatedMember{file: file, id: id}, nil
}
func isolatedPhysical(f *os.File) (objectID, syscall.Stat_t, error) {
	var s syscall.Stat_t
	if f == nil {
		return objectID{}, s, os.ErrInvalid
	}
	if e := syscall.Fstat(int(f.Fd()), &s); e != nil {
		return objectID{}, s, e
	}
	return objectID{Volume: uint64(s.Dev), Low: uint64(s.Ino)}, s, nil
}
func ownedMember(member isolatedMember, dir bool) bool {
	id, s, e := isolatedPhysical(member.file)
	if e != nil || id != member.id || !validObject(id) || s.Uid != uint32(os.Geteuid()) {
		return false
	}
	class := s.Mode & syscall.S_IFMT
	if dir {
		return class == syscall.S_IFDIR && s.Mode&07777 == 0700
	}
	return class == syscall.S_IFREG && s.Mode&07777 == 0600 && s.Nlink == 1
}
func memberFD(x isolatedMember) int { return int(x.file.Fd()) }

func openIsolatedBegin(fd int, readOnly bool) (*isolatedBegin, error) {
	if fd < 3 {
		return nil, os.ErrInvalid
	}
	var e error
	m := &isolatedBegin{}
	ready := false
	defer func() {
		if !ready {
			m.close()
		}
	}()
	if m.root, e = openMemberAt(fd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY); e != nil {
		return nil, e
	}
	if !ownedMember(m.root, true) {
		return nil, os.ErrPermission
	}
	if m.control, e = openMemberAt(memberFD(m.root), "control", syscall.O_RDONLY|syscall.O_DIRECTORY); e != nil {
		return nil, e
	}
	if m.pool, e = openMemberAt(memberFD(m.root), "pool", syscall.O_RDONLY|syscall.O_DIRECTORY); e != nil {
		return nil, e
	}
	if !ownedMember(m.control, true) || !ownedMember(m.pool, true) {
		return nil, os.ErrPermission
	}
	mode := syscall.O_RDWR
	if readOnly {
		mode = syscall.O_RDONLY
	}
	if m.ledger, e = openMemberAt(memberFD(m.control), "begin.journal", mode); e != nil {
		return nil, e
	}
	if m.lock, e = openMemberAt(memberFD(m.control), "begin.fence", mode); e != nil {
		return nil, e
	}
	if m.marker, e = openMemberAt(memberFD(m.control), "install.marker", syscall.O_RDONLY); e != nil {
		return nil, e
	}
	m.authority = boundary{Principal: principal{Family: "linux", Namespace: isolatedSchema, ID: strconv.Itoa(os.Geteuid())},
		Scope: markerScope(m.marker.file), Generation: 1, Root: m.root.id, Pool: m.pool.id, Ledger: m.ledger.id, Lock: m.lock.id}
	if !m.authority.valid() || !m.check() {
		return nil, os.ErrPermission
	}
	ready = true
	return m, nil
}
func (m *isolatedBegin) close() {
	for _, p := range []*isolatedMember{&m.root, &m.control, &m.pool, &m.ledger, &m.lock, &m.marker} {
		if p.file != nil {
			p.file.Close()
			p.file = nil
		}
	}
}
func (m *isolatedBegin) check() bool {
	if !ownedMember(m.root, true) || !m.authority.valid() {
		return false
	}
	seen := map[objectID]bool{m.root.id: true}
	for _, n := range []struct {
		p         isolatedMember
		parent    int
		name      string
		directory bool
	}{
		{m.control, memberFD(m.root), "control", true}, {m.pool, memberFD(m.root), "pool", true},
		{m.ledger, memberFD(m.control), "begin.journal", false}, {m.lock, memberFD(m.control), "begin.fence", false},
		{m.marker, memberFD(m.control), "install.marker", false},
	} {
		if !ownedMember(n.p, n.directory) || n.p.id.Volume != m.root.id.Volume || seen[n.p.id] {
			return false
		}
		seen[n.p.id] = true
		probe, e := openMemberAt(n.parent, n.name, linuxPathOnly)
		if e != nil {
			return false
		}
		closeErr := probe.file.Close()
		if closeErr != nil || probe.id != n.p.id {
			return false
		}
	}
	return markerScope(m.marker.file) == m.authority.Scope

}
func isolatedFlock(fd, op int) error {
	for {
		e := syscall.Flock(fd, op)
		if !errors.Is(e, syscall.EINTR) {
			return e
		}
	}
}
func (m *isolatedBegin) withFence(fn func(held) receipt) (out receipt, err error) {
	if m.held || !m.check() {
		return receipt{}, os.ErrPermission
	}
	if e := isolatedFlock(memberFD(m.lock), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return receipt{}, e
	}
	m.held = true
	defer func() {
		m.held = false
		e := isolatedFlock(memberFD(m.lock), syscall.LOCK_UN)
		if err == nil && e != nil {
			err = e
		}
	}()
	if !m.check() {
		return receipt{}, os.ErrPermission
	}
	return fn(m), nil
}
func (m *isolatedBegin) observeBoundary() (boundary, error) {
	if !m.held || !m.check() {
		return boundary{}, os.ErrPermission
	}
	return m.authority, nil
}
func (m *isolatedBegin) observeTarget(name string) (existence, error) {
	if !m.held || !safeIsolatedName(name) {
		return unknown, os.ErrInvalid
	}
	o, e := openMemberAt(memberFD(m.pool), name, linuxPathOnly)
	if errors.Is(e, syscall.ENOENT) {
		return absent, nil
	}
	if e != nil {
		return unknown, e
	}
	if e = o.file.Close(); e != nil {
		return unknown, e
	}
	return present, nil
}
func (m *isolatedBegin) createExclusive(name string) (child, error) {
	if !m.held || !safeIsolatedName(name) || !m.check() {
		return nil, os.ErrPermission
	}
	if e := syscall.Mkdirat(memberFD(m.pool), name, 0700); e != nil {
		return nil, e
	}
	// Creation and reopen are within the cooperating local pool and flock,
	// not proof against a non-cooperating same-UID OS actor.
	p, e := openMemberAt(memberFD(m.pool), name, syscall.O_RDONLY|syscall.O_DIRECTORY)
	if e != nil {
		return nil, e
	}
	c := &isolatedChild{member: p, pool: m.pool, name: name}
	if !ownedMember(p, true) {
		return c, os.ErrPermission
	}
	return c, m.pool.file.Sync()
}

type isolatedChild struct {
	member, pool isolatedMember
	name         string
}

func (c *isolatedChild) close() { c.member.file.Close() }
func (c *isolatedChild) identity() (objectID, error) {
	if !ownedMember(c.member, true) || !ownedMember(c.pool, true) {
		return objectID{}, os.ErrPermission
	}
	p, e := openMemberAt(memberFD(c.pool), c.name, linuxPathOnly)
	if e != nil {
		return objectID{}, e
	}
	e = p.file.Close()
	if e != nil || p.id != c.member.id {
		return objectID{}, os.ErrPermission
	}
	return c.member.id, nil
}

// A read only proof of the current named child while the native journal fence
// is held. This is not a durable lease; the caller must independently retain
// the same physical directory for any later authorized use.
func supportsChildObservation() bool { return true }
func (m *isolatedBegin) currentChild(name string, want objectID) (observedChild, bool) {
	if !m.held || !safeIsolatedName(name) || !validChildID(m.authority, want) {
		return observedChild{}, false
	}
	p, e := openMemberAt(memberFD(m.pool), name, syscall.O_RDONLY|syscall.O_DIRECTORY)
	if e != nil {
		return observedChild{}, false
	}
	defer p.file.Close()
	return observedChild{Volume: strconv.FormatUint(want.Volume, 10), Inode: strconv.FormatUint(want.Low, 10)}, p.id == want && ownedMember(p, true)
}
