//go:build windows && amd64

package cooperative

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

const ntFileOpen = 1
const ntFileCreate = 2
const ntFileCreatedInformation = 2
const ntReadAttributes = 0x80
const ntReadControl = 0x20000
const ntSynchronize = 0x100000
const ntDirTraverse = 0x20
const ntDirAddSubdirectory = 0x4
const ntSynchronousNonAlert = 0x20
const ntDirectoryFile = 0x1
const ntNonDirectoryFile = 0x40
const ntOpenReparsePoint = 0x200000
const ntCaseInsensitive = 0x40
const ntDontReparse = 0x1000
const ntStatusNameNotFound = 0xc0000034
const ntStatusNoSuchFile = 0xc000000f

const ntDirAccess = ntReadAttributes | ntReadControl | ntSynchronize | ntDirTraverse
const ntFileRead = ntReadAttributes | ntReadControl | ntSynchronize | syscall.GENERIC_READ
const ntFileWrite = ntFileRead | syscall.GENERIC_WRITE

var wnt = syscall.NewLazyDLL("ntdll.dll")
var wkr = syscall.NewLazyDLL("kernel32.dll")
var wadv = syscall.NewLazyDLL("advapi32.dll")
var nativeCreateAt = wnt.NewProc("NtCreateFile")
var isolatedLockEx = wkr.NewProc("LockFileEx")
var isolatedUnlockEx = wkr.NewProc("UnlockFileEx")
var isolatedVolumeByHandle = wkr.NewProc("GetVolumeInformationByHandleW")
var isolatedFinalPath = wkr.NewProc("GetFinalPathNameByHandleW")
var isolatedGetSecurity = wadv.NewProc("GetSecurityInfo")
var isolatedIsValidACL = wadv.NewProc("IsValidAcl")
var isolatedGetACLInfo = wadv.NewProc("GetAclInformation")
var isolatedGetAce = wadv.NewProc("GetAce")
var isolatedIsValidSid = wadv.NewProc("IsValidSid")
var isolatedSidLength = wadv.NewProc("GetLengthSid")

type winUnicodeString struct {
	Length, MaximumLength uint16
	Buffer                *uint16
}
type winObjectAttributes struct {
	Length                                       uint32
	RootDirectory                                syscall.Handle
	ObjectName                                   *winUnicodeString
	Attributes                                   uint32
	SecurityDescriptor, SecurityQualityOfService unsafe.Pointer
}
type winIOStatus struct{ Status, Information uintptr }
type winACLEnvelope struct{ Count, BytesInUse, BytesFree uint32 }
type winACEHeader struct {
	Type, Flags uint8
	Size        uint16
}

type isolatedMember struct {
	file *os.File
	id   objectID
}
type isolatedBegin struct {
	root, control, pool, ledger, lock, marker isolatedMember
	authority                                 boundary
	owner                                     string
	held                                      bool
}

func winNativeOpenAt(parent *os.File, name string, access uint32, options, disposition uintptr) (*os.File, error) {
	if parent == nil || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:\x00") {
		return nil, os.ErrInvalid
	}
	if e := nativeCreateAt.Find(); e != nil {
		return nil, e
	}
	text, e := syscall.UTF16FromString(name)
	if e != nil || len(text) > 256 {
		return nil, os.ErrInvalid
	}
	u := winUnicodeString{Length: uint16((len(text) - 1) * 2), MaximumLength: uint16(len(text) * 2), Buffer: &text[0]}
	attrs := winObjectAttributes{RootDirectory: syscall.Handle(parent.Fd()), ObjectName: &u,
		Attributes: ntCaseInsensitive | ntDontReparse}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var h syscall.Handle
	var status winIOStatus
	attributes := uintptr(0)
	if disposition == ntFileCreate {
		attributes = syscall.FILE_ATTRIBUTE_NORMAL
	}
	r, _, _ := nativeCreateAt.Call(uintptr(unsafe.Pointer(&h)), uintptr(access),
		uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&status)), 0, attributes,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, disposition,
		options|ntSynchronousNonAlert|ntOpenReparsePoint, 0, 0)
	runtime.KeepAlive(parent)
	runtime.KeepAlive(&attrs)
	runtime.KeepAlive(text)
	if v := uint32(r); v != 0 {
		if h != 0 && h != syscall.InvalidHandle {
			syscall.CloseHandle(h)
		}
		if v == ntStatusNameNotFound || v == ntStatusNoSuchFile {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("fixture NT relative open failed (status 0x%08x)", v)
	}
	if h == 0 || h == syscall.InvalidHandle {
		return nil, os.ErrInvalid
	}
	f := os.NewFile(uintptr(h), "isolated-ntfs-member")
	if f == nil {
		syscall.CloseHandle(h)
		return nil, os.ErrInvalid
	}
	if disposition == ntFileCreate && status.Information != ntFileCreatedInformation {
		f.Close()
		return nil, errors.New("exclusive creation was not proved")
	}
	return f, nil
}

func winIsolatedPhysical(f *os.File, dir bool) (objectID, error) {
	if f == nil {
		return objectID{}, os.ErrInvalid
	}
	handle := syscall.Handle(f.Fd())
	var meta syscall.ByHandleFileInformation
	if e := syscall.GetFileInformationByHandle(handle, &meta); e != nil {
		return objectID{}, e
	}
	if kind, e := syscall.GetFileType(handle); e != nil || kind != syscall.FILE_TYPE_DISK {
		return objectID{}, os.ErrPermission
	}
	if meta.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(meta.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0) != dir ||
		(!dir && meta.NumberOfLinks != 1) {
		return objectID{}, os.ErrPermission
	}
	id := objectID{Volume: uint64(meta.VolumeSerialNumber), Low: uint64(meta.FileIndexHigh)<<32 | uint64(meta.FileIndexLow)}
	if !validObject(id) {
		return objectID{}, os.ErrPermission
	}
	runtime.KeepAlive(f)
	return id, nil
}

func winIsolatedVolume(f *os.File) bool {
	if e := isolatedVolumeByHandle.Find(); e != nil {
		return false
	}
	if e := isolatedFinalPath.Find(); e != nil {
		return false
	}
	var name [32]uint16
	r, _, _ := isolatedVolumeByHandle.Call(f.Fd(), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if r == 0 || syscall.UTF16ToString(name[:]) != "NTFS" {
		return false
	}
	var path [1024]uint16
	// Option 1 selects a volume GUID, 8 selects the opened name. This is a
	// positive local-volume check; its path is never used for a file operation.
	n, _, _ := isolatedFinalPath.Call(f.Fd(), uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 1|8)
	runtime.KeepAlive(f)
	return n > 0 && n < uintptr(len(path)) && strings.HasPrefix(syscall.UTF16ToString(path[:n]), "\\\\?\\Volume{")
}

func winIsolatedUser() (string, error) {
	token, e := syscall.OpenCurrentProcessToken()
	if e != nil {
		return "", e
	}
	defer token.Close()
	u, e := token.GetTokenUser()
	if e != nil || u.User.Sid == nil {
		return "", os.ErrPermission
	}
	return u.User.Sid.String()
}

// Strict opt-in ACL subset for a fresh isolated root. This does not change
// ACLs or authorize an independently administered real workspace. Unknown
// ACE kinds, NULL DACLs, foreign allow ACEs, or inability to read are refused.
func winIsolatedACL(f *os.File, owner string) bool {
	for _, p := range []*syscall.LazyProc{isolatedGetSecurity, isolatedIsValidACL, isolatedGetACLInfo, isolatedGetAce, isolatedIsValidSid, isolatedSidLength} {
		if e := p.Find(); e != nil {
			return false
		}
	}
	var sid *syscall.SID
	var acl, desc unsafe.Pointer
	r, _, _ := isolatedGetSecurity.Call(f.Fd(), 1, 0x1|0x4, uintptr(unsafe.Pointer(&sid)), 0,
		uintptr(unsafe.Pointer(&acl)), 0, uintptr(unsafe.Pointer(&desc)))
	runtime.KeepAlive(f)
	if desc != nil {
		defer syscall.LocalFree(syscall.Handle(uintptr(desc)))
	}
	if r != 0 || sid == nil || acl == nil || desc == nil {
		return false
	}
	if s, e := sid.String(); e != nil || s != owner {
		return false
	}
	if ok, _, _ := isolatedIsValidACL.Call(uintptr(acl)); ok == 0 {
		return false
	}
	var count winACLEnvelope
	ok, _, _ := isolatedGetACLInfo.Call(uintptr(acl), uintptr(unsafe.Pointer(&count)), unsafe.Sizeof(count), 2)
	if ok == 0 || count.Count < 1 || count.Count > 64 || count.BytesInUse < 8 || count.BytesInUse > 65535 {
		return false
	}
	for idx := uint32(0); idx < count.Count; idx++ {
		var ace unsafe.Pointer
		b, _, _ := isolatedGetAce.Call(uintptr(acl), uintptr(idx), uintptr(unsafe.Pointer(&ace)))
		if b == 0 || ace == nil {
			return false
		}
		h := (*winACEHeader)(ace)
		if h.Size < 20 || h.Size > uint16(count.BytesInUse) || (h.Type != 0 && h.Type != 1) {
			return false
		}
		if h.Type == 1 {
			continue
		}
		part := unsafe.Add(ace, 8)
		if yes, _, _ := isolatedIsValidSid.Call(uintptr(part)); yes == 0 {
			return false
		}
		length, _, _ := isolatedSidLength.Call(uintptr(part))
		if length < 12 || length > uintptr(h.Size-8) {
			return false
		}
		s, e := (*syscall.SID)(part).String()
		if e != nil || (s != owner && s != "S-1-5-18" && s != "S-1-5-32-544") {
			return false
		}
	}
	return true
}

func mWinOpen(parent *os.File, name string, dir bool, access uint32) (isolatedMember, error) {
	flags := uintptr(ntNonDirectoryFile)
	if dir {
		flags = ntDirectoryFile
	}
	f, e := winNativeOpenAt(parent, name, access, flags, ntFileOpen)
	if e != nil {
		return isolatedMember{}, e
	}
	id, e := winIsolatedPhysical(f, dir)
	if e != nil {
		f.Close()
		return isolatedMember{}, e
	}
	return isolatedMember{file: f, id: id}, nil
}

func openIsolatedWindows(root *os.File, readOnly bool) (*isolatedBegin, error) {
	owner, e := winIsolatedUser()
	if e != nil {
		return nil, e
	}
	rootID, e := winIsolatedPhysical(root, true)
	if e != nil || !winIsolatedVolume(root) || !winIsolatedACL(root, owner) {
		return nil, os.ErrPermission
	}
	m := &isolatedBegin{root: isolatedMember{file: root, id: rootID}, owner: owner}
	ok := false
	defer func() {
		if !ok {
			m.close()
		}
	}()
	if m.control, e = mWinOpen(root, "control", true, ntDirAccess); e != nil {
		return nil, e
	}
	poolAccess, fileAccess := uint32(ntDirAccess|ntDirAddSubdirectory), uint32(ntFileWrite)
	if readOnly {
		poolAccess = ntDirAccess
		fileAccess = ntFileRead
	}
	if m.pool, e = mWinOpen(root, "pool", true, poolAccess); e != nil {
		return nil, e
	}
	if m.ledger, e = mWinOpen(m.control.file, "begin.journal", false, fileAccess); e != nil {
		return nil, e
	}
	if m.lock, e = mWinOpen(m.control.file, "begin.fence", false, fileAccess); e != nil {
		return nil, e
	}
	if m.marker, e = mWinOpen(m.control.file, "install.marker", false, ntFileRead); e != nil {
		return nil, e
	}
	m.authority = boundary{Principal: principal{Family: "windows", Namespace: isolatedSchema, ID: owner},
		Scope: markerScope(m.marker.file), Generation: 1, Root: m.root.id, Pool: m.pool.id, Ledger: m.ledger.id, Lock: m.lock.id}
	if !m.authority.valid() || !m.check() {
		return nil, os.ErrPermission
	}
	ok = true
	return m, nil
}

func (m *isolatedBegin) close() {
	// Root is borrowed from the test supervisor/caller.
	for _, p := range []*isolatedMember{&m.control, &m.pool, &m.ledger, &m.lock, &m.marker} {
		if p.file != nil {
			p.file.Close()
			p.file = nil
		}
	}
}

func (m *isolatedBegin) check() bool {
	rootID, e := winIsolatedPhysical(m.root.file, true)
	if e != nil || rootID != m.root.id || !m.authority.valid() || !winIsolatedACL(m.root.file, m.owner) {
		return false
	}
	seen := map[objectID]bool{m.root.id: true}
	for _, n := range []struct {
		p         isolatedMember
		parent    *os.File
		name      string
		directory bool
	}{
		{m.control, m.root.file, "control", true}, {m.pool, m.root.file, "pool", true},
		{m.ledger, m.control.file, "begin.journal", false}, {m.lock, m.control.file, "begin.fence", false},
		{m.marker, m.control.file, "install.marker", false},
	} {
		id, e := winIsolatedPhysical(n.p.file, n.directory)
		if e != nil || id != n.p.id || id.Volume != m.root.id.Volume || seen[id] || !winIsolatedACL(n.p.file, m.owner) {
			return false
		}
		seen[id] = true
		access := uint32(ntReadAttributes | ntReadControl | ntSynchronize)
		if n.directory {
			access |= ntDirTraverse
		}
		probe, e := mWinOpen(n.parent, n.name, n.directory, access)
		if e != nil {
			return false
		}
		closeErr := probe.file.Close()
		if closeErr != nil || probe.id != id {
			return false
		}
	}
	return markerScope(m.marker.file) == m.authority.Scope

}

func (m *isolatedBegin) withFence(fn func(held) receipt) (out receipt, err error) {
	if m.held || !m.check() {
		return receipt{}, os.ErrPermission
	}
	if e := isolatedLockEx.Find(); e != nil {
		return receipt{}, e
	}
	if e := isolatedUnlockEx.Find(); e != nil {
		return receipt{}, e
	}
	var ov syscall.Overlapped
	r, _, e := isolatedLockEx.Call(m.lock.file.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	if r == 0 {
		return receipt{}, e
	} // one-byte exclusive nonblocking range
	m.held = true
	defer func() {
		m.held = false
		n, _, e := isolatedUnlockEx.Call(m.lock.file.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
		if n == 0 && err == nil {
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
	f, e := winNativeOpenAt(m.pool.file, name, ntReadAttributes|ntSynchronize, 0, ntFileOpen)
	if errors.Is(e, os.ErrNotExist) {
		return absent, nil
	}
	if e != nil {
		return unknown, e
	}
	if e = f.Close(); e != nil {
		return unknown, e
	}
	return present, nil
}

func (m *isolatedBegin) createExclusive(name string) (child, error) {
	if !m.held || !safeIsolatedName(name) || !m.check() {
		return nil, os.ErrPermission
	}
	f, e := winNativeOpenAt(m.pool.file, name, ntDirAccess, ntDirectoryFile, ntFileCreate)
	if e != nil {
		return nil, e
	}
	c := &isolatedChild{file: f, pool: m.pool.file, name: name, owner: m.owner}
	id, e := winIsolatedPhysical(f, true)
	if e != nil || !winIsolatedACL(f, m.owner) {
		return c, os.ErrPermission
	}
	c.id = id
	// No post-create name reopen to obtain the authoritative handle; the
	// identity check below separately compares the immediate relative name.
	// This proves current visibility, not Windows power-loss durability.
	return c, nil
}

type isolatedChild struct {
	file, pool  *os.File
	name, owner string
	id          objectID
}

func (c *isolatedChild) close() { c.file.Close() }
func (c *isolatedChild) identity() (objectID, error) {
	id, e := winIsolatedPhysical(c.file, true)
	if e != nil || id != c.id || !winIsolatedACL(c.file, c.owner) {
		return objectID{}, os.ErrPermission
	}
	p, e := mWinOpen(c.pool, c.name, true, ntDirAccess)
	if e != nil {
		return objectID{}, e
	}
	if e = p.file.Close(); e != nil || p.id != id {
		return objectID{}, os.ErrPermission
	}
	return id, nil
}

// Serve the same existing journal identity and the full native FileIdInfo.
// No persisted old journal identity is widened or rewritten.
func supportsChildObservation() bool { return ordinaryWindowsToken() }
func (m *isolatedBegin) currentChild(name string, want objectID) (observedChild, bool) {
	if !m.held || !safeIsolatedName(name) || !validChildID(m.authority, want) {
		return observedChild{}, false
	}
	f, e := mWinOpen(m.pool.file, name, true, ntDirAccess)
	if e != nil {
		return observedChild{}, false
	}
	defer f.file.Close()
	if f.id != want || !winIsolatedACL(f.file, m.owner) {
		return observedChild{}, false
	}
	return fullWindowsChild(f.file)
}
