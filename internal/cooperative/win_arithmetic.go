//go:build windows && amd64

package cooperative

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type fullFileID struct {
	Volume uint64
	ID     [16]byte
}

func ordinaryWindowsToken() bool {
	t, e := syscall.OpenCurrentProcessToken()
	if e != nil {
		return false
	}
	defer t.Close()
	var level, returned uint32
	r, _, _ := wadv.NewProc("GetTokenInformation").Call(uintptr(t), 20, uintptr(unsafe.Pointer(&level)), 4, uintptr(unsafe.Pointer(&returned)))
	return r != 0 && returned == 4 && level == 0
}
func fullWindowsChild(f *os.File) (observedChild, bool) {
	id, e := winIsolatedPhysical(f, true)
	if e != nil || !winIsolatedVolume(f) {
		return observedChild{}, false
	}
	var v fullFileID
	r, _, _ := wkr.NewProc("GetFileInformationByHandleEx").Call(f.Fd(), 18, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
	if r == 0 || v.Volume == 0 || v.ID == ([16]byte{}) {
		return observedChild{}, false
	}
	return observedChild{Volume: strconv.FormatUint(id.Volume, 10), Inode: strconv.FormatUint(id.Low, 10),
		VolumeSerial: strconv.FormatUint(v.Volume, 10), FileID: hex.EncodeToString(v.ID[:])}, true
}

type fixedArithmetic struct {
	StartedAt int64 `json:"started_at"`
	Addends   []int `json:"addends"`
}
type fixedReply struct {
	Phase    string        `json:"phase"`
	Physical observedChild `json:"physical"`
	Answer   *int          `json:"answer,omitempty"`
}

func goodAddends(a []int) bool {
	if len(a) < 2 || len(a) > 8 {
		return false
	}
	for _, v := range a {
		if v < -9999 || v > 9999 {
			return false
		}
	}
	return true
}
func decodeExact(b []byte, theValue any) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(theValue) != nil {
		return false
	}
	var extra any
	return dec.Decode(&extra) == io.EOF
}
func heldWindowsArithmetic(a []string, in io.Reader, out io.Writer) int {
	if len(a) != 3 || len(a[0]) != 64 || !validLogical.MatchString(a[1]) || !validLogical.MatchString(a[2]) || a[1] == a[2] || !ordinaryWindowsToken() {
		return 3
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return 3
	}
	loc := filepath.Join(home, ".wkeep-cooperative-v1")
	sel, e := load(loc, a[0])
	if e != nil {
		return 3
	}
	// Hold the full drive-to-workspace chain without FILE_SHARE_DELETE.
	p, anc, n, e := parents(sel.Root)
	if e != nil {
		return 3
	}
	defer closeFiles(anc)
	rt, e := mWinOpen(p, n, true, ntDirAccess)
	if e != nil {
		return 3
	}
	defer rt.file.Close()
	m, e := manager(rt.file, true)
	if e != nil {
		return 3
	}
	defer m.close()
	if m.authority != sel.Anchor {
		return 3
	}
	work, req := a[1], a[2]
	name := targetName(work)
	var child *os.File
	var proof observedChild
	acquire := func(first bool) bool {
		got, err := m.withFence(func(held) receipt {
			current, e := load(loc, a[0])
			if e != nil || current != sel {
				return hold("changed-selection")
			}
			rec, e := m.readIsolated()
			if e != nil || rec.Work[work] != req {
				return hold("changed-registration")
			}
			b, ok := rec.Children[req]
			if !ok || b.Intent.Request.WorkID != work {
				return hold("unbound")
			}
			ch, e := mWinOpen(m.pool.file, name, true, ntDirAccess)
			if e != nil {
				return hold("missing-child")
			}
			closeLocal := true
			defer func() {
				if closeLocal {
					ch.file.Close()
				}
			}()
			if ch.id != b.Child || !winIsolatedACL(ch.file, m.owner) {
				return hold("foreign-child")
			}
			now, ok := fullWindowsChild(ch.file)
			if !ok || !m.check() {
				return hold("physical")
			}
			if first {
				child = ch.file
				proof = now
				closeLocal = false
			} else {
				pinned, ok := fullWindowsChild(child)
				if !ok || pinned != proof || now != proof || !winIsolatedACL(child, m.owner) {
					return hold("different-child")
				}
			}
			return receipt{Status: "read"}
		})
		return err == nil && got.Status == "read"
	}
	if !acquire(true) {
		if child != nil {
			child.Close()
		}
		return 3
	}
	defer child.Close()
	if json.NewEncoder(out).Encode(fixedReply{Phase: "ready", Physical: proof}) != nil {
		return 3
	}
	// The enclosing authenticated Runner sends exactly one bounded command,
	// only after its genuine Hub start reply. Same-user IPC is not a separate
	// authorization provider. Nothing is executed on EOF or expiry.
	data := make(chan []byte, 1)
	go func() {
		b, e := io.ReadAll(io.LimitReader(in, 4097))
		if e != nil || len(b) > 4096 {
			data <- nil
		} else {
			data <- b
		}
	}()
	var command fixedArithmetic
	select {
	case b := <-data:
		if !decodeExact(b, &command) {
			return 3
		}
	case <-time.After(30 * time.Second):
		return 3
	}
	if command.StartedAt <= 0 || !goodAddends(command.Addends) || !acquire(false) {
		return 3
	}
	cur, _ := syscall.GetCurrentProcess()
	var inherited syscall.Handle
	if syscall.DuplicateHandle(cur, syscall.Handle(child.Fd()), cur, &inherited, 0, true, syscall.DUPLICATE_SAME_ACCESS) != nil {
		return 3
	}
	defer syscall.CloseHandle(inherited)
	exe, e := os.Executable()
	if e != nil {
		return 3
	}
	args := make([]string, len(command.Addends))
	for i, v := range command.Addends {
		args[i] = strconv.Itoa(v)
	}
	packed, e := json.Marshal(proof)
	if e != nil {
		return 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "child", strconv.FormatUint(uint64(inherited), 10), string(packed), strings.Join(args, ","))
	cmd.Dir = filepath.Join(sel.Root, "pool", name)
	// Go's Windows implementation uses PROC_THREAD_ATTRIBUTE_HANDLE_LIST;
	// no broad inheritance of unrelated handles. Child is this exact fixed executable.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, AdditionalInheritedHandles: []syscall.Handle{inherited}}
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot")}
	b, e := cmd.Output()
	if e != nil || len(b) > 4096 {
		return 3
	}
	var answer fixedReply
	if !decodeExact(b, &answer) || answer.Phase != "completed" || answer.Physical != proof || answer.Answer == nil {
		return 3
	}
	total := 0
	for _, v := range command.Addends {
		total += v
	}
	if total != *answer.Answer || !acquire(false) {
		return 3
	}
	if json.NewEncoder(out).Encode(answer) != nil {
		return 3
	}
	return 0
}
func arithmeticChild(a []string, out io.Writer) int {
	if len(a) != 3 || !ordinaryWindowsToken() {
		return 3
	}
	h, e := strconv.ParseUint(a[0], 10, 64)
	if e != nil || h == 0 {
		return 3
	}
	inherited := os.NewFile(uintptr(h), "inherited-ntfs-directory")
	if inherited == nil {
		return 3
	}
	defer inherited.Close()
	var expected observedChild
	if !decodeExact([]byte(a[1]), &expected) {
		return 3
	}
	first, ok := fullWindowsChild(inherited)
	if !ok || first != expected {
		return 3
	}
	cwd, e := os.Getwd()
	if e != nil {
		return 3
	}
	p, anc, n, e := parents(cwd)
	if e != nil {
		return 3
	}
	defer closeFiles(anc)
	named, e := mWinOpen(p, n, true, ntDirAccess)
	if e != nil {
		return 3
	}
	defer named.file.Close()
	second, ok := fullWindowsChild(named.file)
	if !ok || second != first {
		return 3
	}
	owner, e := winIsolatedUser()
	if e != nil || !winIsolatedACL(named.file, owner) || !winIsolatedACL(inherited, owner) {
		return 3
	}
	vals := strings.Split(a[2], ",")
	v := make([]int, len(vals))
	for i, t := range vals {
		n, e := strconv.Atoi(t)
		if e != nil || strconv.Itoa(n) != t {
			return 3
		}
		v[i] = n
	}
	if !goodAddends(v) {
		return 3
	}
	total := 0
	for _, n := range v {
		total += n
	}
	if json.NewEncoder(out).Encode(fixedReply{Phase: "completed", Physical: second, Answer: &total}) != nil {
		return 3
	}
	return 0
}

// Dedicated Windows arithmetic integration binary, not a Wkeep registration command.
// This does not create directories, delete files, run a shell or issue Hub authority.
func FixedArithmeticWindows(a []string, in io.Reader, out io.Writer) int {
	if len(a) == 0 {
		return 3
	}
	switch a[0] {
	case "hold":
		return heldWindowsArithmetic(a[1:], in, out)
	case "child":
		return arithmeticChild(a[1:], out)
	default:
		return 3
	}
}
