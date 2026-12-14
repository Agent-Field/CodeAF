//go:build linux

package executor

// fence_linux.go applies the fence (fence.go) with the same two kernel
// features the Linux jail uses, through the same re-executed helper:
//
//   - a private MOUNT namespace, inside which every hidden folder is covered
//     by an empty unreadable tmpfs, every hidden file and container socket by
//     an unreadable empty file, every read-only folder is bound read-only over
//     itself, and the job's own temp folder is bound over /tmp;
//   - LANDLOCK, which then lets the command read anywhere and write only in
//     the checkout, the repository's git folder, the job's temp and cache
//     folders, /dev, and what the person allowed.
//
// There is NO network namespace: the fence keeps the network on. The order is
// the jail's: mounts first, because a landlocked process may not mount.

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"syscall"
	"unsafe"

	"github.com/Agent-Field/codeaf/internal/stated"
	"golang.org/x/sys/unix"
)

// fenceArg is the helper's mode word for a fenced command.
const fenceArg = "fence"

// fenceSpec is what the helper is handed: the fence and how much of it this
// kernel can apply.
type fenceSpec struct {
	Fence Fence     `json:"fence"`
	Mode  fenceMode `json:"mode"`
}

// fenceMode is how much of the fence this kernel applies.
type fenceMode string

const (
	// fenceFull: a mount namespace hides and binds, then Landlock limits.
	fenceFull fenceMode = "full"
	// fenceLandlock: no namespaces (Ubuntu's AppArmor refuses them to an
	// unprivileged binary by default), so Landlock does all of it: writes
	// limited, and the hidden paths left out of what may be read.
	fenceLandlock fenceMode = "landlock"
	// fenceNone: neither; the command runs as it is.
	fenceNone fenceMode = ""
)

// fenceModeInTests stands in for a kernel that supports less (or more) of the
// fence than the one the tests run on. Only test support installs it;
// production always asks the kernel.
var fenceModeInTests func() fenceMode

// thisFenceMode is what this kernel supports.
func thisFenceMode() fenceMode {
	mode, _ := fenceSupport()
	return mode
}

func fenceSupport() (fenceMode, string) {
	if fenceModeInTests != nil {
		return fenceModeInTests(), ""
	}
	c := Probe()
	if !c.Landlock {
		return fenceNone, ""
	}
	if !c.UserNS {
		return fenceLandlock, ""
	}
	if reason := ProbeFenceMounts(); reason != "" {
		return fenceLandlock, reason
	}
	return fenceFull, ""
}

// confineFence rewrites cmd to run under the helper. With neither user
// namespaces nor Landlock the command runs as it is, which [FenceLimitLine]
// says once, UNLESS THE FENCE IS REQUIRED: a required fence that cannot be
// applied refuses the command, because running it open is exactly the thing
// the requirement exists to prevent.
func confineFence(cmd *exec.Cmd, f *Fence) error {
	if cmd.Err != nil {
		return cmd.Err
	}
	mode, reason := fenceSupport()
	if mode == fenceNone {
		return f.mustConfine()
	}
	if len(f.Closed) > 0 && mode != fenceFull {
		return partialStoreRefusal(reason)
	}
	if _, ok := fenceScope(f, landlockABI()); !ok {
		// A required fence that cannot keep this chat's local sockets apart from
		// another's is no fence at all for the thing it was required for.
		return ErrFenceRequired
	}
	if _, ok := fenceNet(f, landlockABI()); !ok {
		// The same for a required fence told to keep the network to a list of
		// ports: a kernel that cannot do it would run the command with the whole
		// network, which is the thing the list was written to prevent.
		return ErrFenceRequired
	}
	spec, err := writeFenceSpec(f, mode)
	if err != nil {
		return err
	}
	if mode == fenceFull {
		cmd.SysProcAttr = withNamespaces(cmd.SysProcAttr, false)
	}
	cmd.Args = append([]string{helperName, fenceArg, spec, cmd.Path}, cmd.Args...)
	cmd.Path = "/proc/self/exe"
	return nil
}

// storeFenceHere is [StoreFenceEnforceable] on Linux: only the full fence
// (user namespaces and Landlock) holds a closed store.
func storeFenceHere() error {
	mode, reason := fenceSupport()
	switch mode {
	case fenceFull:
		return nil
	case fenceLandlock:
		return partialStoreRefusal(reason)
	}
	return ErrStoreUnfenced
}

func partialStoreRefusal(reason string) error {
	if reason == "" {
		return ErrStoreNeedsFullFence
	}
	return stated.Wrap("The factory step was not run because its fence could not mount the job folders: "+reason+".", ErrStoreNeedsFullFence)
}

// writeFenceSpec keeps the helper's spec in a file beside the job's folders and
// answers its path. It is a file and not an argument because the read grants
// can run to thousands of paths, past what one argument may hold, and it is
// named by its content so a fence written once is read by every command after.
func writeFenceSpec(f *Fence, mode fenceMode) (string, error) {
	data, err := json.Marshal(fenceSpec{Fence: *f, Mode: mode})
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(f.Tmp), "spec-"+fenceDigest(string(data))+".json")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	temp, err := os.CreateTemp(filepath.Dir(f.Tmp), "spec-*.tmp")
	if err != nil {
		return "", err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		os.Remove(temp.Name())
		return "", err
	}
	if err := temp.Close(); err != nil {
		os.Remove(temp.Name())
		return "", err
	}
	return path, os.Rename(temp.Name(), path)
}

// fenceLimit is what this kernel leaves out of the fence, "" when nothing.
func fenceLimit() string {
	switch thisFenceMode() {
	case fenceFull:
		return ""
	case fenceLandlock:
		return FencePartialLine
	}
	return FenceDegradedLine
}

// runFenceHelper runs inside the new namespaces; it only returns on failure.
func runFenceHelper(specPath, path string, argv []string) int {
	var spec fenceSpec
	raw, err := os.ReadFile(specPath)
	if err == nil {
		err = json.Unmarshal(raw, &spec)
	}
	if err != nil {
		os.Stderr.WriteString("jail: " + err.Error() + "\n")
		return 126
	}
	f := spec.Fence
	if spec.Mode == fenceLandlock {
		if err := fenceLandlockOnly(&f); err != nil {
			os.Stderr.WriteString("jail: " + err.Error() + "\n")
			return 126
		}
		err = syscall.Exec(path, argv, os.Environ())
		os.Stderr.WriteString("jail: exec: " + err.Error() + "\n")
		return 127
	}
	// THE WORKING FOLDER IS TAKEN AGAIN ONCE THE FENCE IS BUILT: the command
	// started in it before the store was covered, and a folder held from
	// before a mount still reads what the mount covers.
	cwd, err := os.Getwd()
	if err != nil {
		os.Stderr.WriteString("jail: " + err.Error() + "\n")
		return 126
	}
	steps := []func() error{
		privateMounts,
		func() error { return fenceTmp(&f) },
		func() error { return fenceHide(&f) },
		func() error { return fenceReadOnly(&f) },
		func() error { return os.Chdir(cwd) },
		func() error { return fenceLandlockRules(&f) },
		dropCaps,
	}
	for _, step := range steps {
		if err := step(); err != nil {
			os.Stderr.WriteString("jail: " + err.Error() + "\n")
			return 126
		}
	}
	err = syscall.Exec(path, argv, os.Environ())
	os.Stderr.WriteString("jail: exec: " + err.Error() + "\n")
	return 127
}

// fenceSharesTmp is whether the job's own folders live under the shared /tmp,
// which then stays as it is: binding over it would hide them.
func fenceSharesTmp(f *Fence) bool {
	for _, p := range []string{f.Root, f.Tmp, f.Cache} {
		if livesInTmp(p) {
			return true
		}
	}
	return false
}

func privateMounts() error {
	return unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, "")
}

func bindFolder(source, target string) error {
	return unix.Mount(source, target, "", unix.MS_BIND|unix.MS_REC, "")
}

// fenceTmp gives the command the job's own temp folder at /tmp, so a tool that
// writes /tmp by name writes beside the job and finds there what it wrote on
// the last call.
func fenceTmp(f *Fence) error {
	if fenceSharesTmp(f) {
		return nil
	}
	return bindFolder(f.Tmp, tmpHome)
}

// fenceHide covers each hidden path that exists: a folder with an empty
// unreadable tmpfs, a file or a socket with the unreadable blank file.
func fenceHide(f *Fence) error {
	// A CLOSED FOLDER IS COVERED FIRST, with its open entries bound back, so a
	// hidden path beneath one of them is then covered where it is seen.
	for _, p := range f.Closed {
		if err := fenceClose(f, p); err != nil {
			return errors.New("close " + p + ": " + err.Error())
		}
	}
	for _, p := range append(append([]string(nil), f.Hidden...), f.Sockets...) {
		if slices.Contains(f.Closed, p) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if info.IsDir() {
			err = mountTmpfs(p, "mode=000")
		} else {
			err = unix.Mount(f.Blank, p, "", unix.MS_BIND, "")
		}
		if err != nil {
			return errors.New("hide " + p + ": " + err.Error())
		}
	}
	return nil
}

// fenceClose covers the closed folder dir with an empty tmpfs and binds each
// of its open entries back where it was: each is held open first, since the
// cover hides it, and bound from that handle. The cover is then read-only, so
// nothing new is written into it. A folder that cannot be covered fails the
// command; nothing runs with it open.
func fenceClose(f *Fence, dir string) error {
	type held struct {
		path string
		fd   int
		dir  bool
	}
	var open []held
	defer func() {
		for _, h := range open {
			unix.Close(h.fd)
		}
	}()
	for _, r := range f.Reopened {
		if !within(r, dir) {
			continue
		}
		info, err := os.Lstat(r)
		if err != nil {
			continue
		}
		fd, err := unix.Open(r, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		open = append(open, held{r, fd, info.IsDir()})
	}
	if err := mountTmpfs(dir, "mode=755"); err != nil {
		return os.NewSyscallError("tmpfs mount", err)
	}
	sort.Slice(open, func(i, j int) bool { return len(open[i].path) < len(open[j].path) })
	for _, h := range open {
		if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
			return err
		}
		if h.dir {
			if err := os.Mkdir(h.path, 0o755); err != nil && !os.IsExist(err) {
				return err
			}
		} else if file, err := os.OpenFile(h.path, os.O_CREATE|os.O_WRONLY, 0o600); err != nil {
			return err
		} else {
			file.Close()
		}
		if err := bindFolder("/proc/self/fd/"+strconv.Itoa(h.fd), h.path); err != nil {
			return os.NewSyscallError("reopen store bind mount", err)
		}
	}
	err := unix.Mount("", dir, "", unix.MS_REMOUNT|unix.MS_BIND|unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV, "")
	return os.NewSyscallError("read-only store remount", err)
}

// lockedFlags are the mount flags a user namespace may not drop on a remount,
// so a read-only remount carries whichever of them the mount already has.
const lockedFlags = unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC | unix.MS_NOATIME | unix.MS_NODIRATIME | unix.MS_RELATIME

// fenceReadOnly binds each read-only path that exists over itself, read-only.
func fenceReadOnly(f *Fence) error {
	for _, p := range f.ReadOnly {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := bindFolder(p, p); err != nil {
			return errors.New("read-only " + p + ": " + err.Error())
		}
		if err := remountReadOnly(p); err != nil {
			return errors.New("read-only " + p + ": " + err.Error())
		}
	}
	return nil
}

func remountReadOnly(p string) error {
	var st unix.Statfs_t
	if err := unix.Statfs(p, &st); err != nil {
		return err
	}
	flags := uintptr(unix.MS_BIND|unix.MS_REMOUNT|unix.MS_RDONLY) | (uintptr(st.Flags) & lockedFlags)
	return unix.Mount("", p, "", flags, "")
}

// abstractScopeABI is the first Landlock ABI that can scope abstract Unix sockets
// (Linux 6.12).
const abstractScopeABI = 6

// fenceScope is the Landlock scope a fence asks for and whether this kernel can
// give it. ONLY A REQUIRED FENCE SCOPES: abstract Unix sockets have no owner and
// no file mode, so every process in one network namespace can connect to every
// other's, and a hosted chat shares that namespace with every other chat on its
// machine. A command inside the scope cannot connect to an abstract socket made
// outside its own fence (which also means two separate commands of one chat do
// not reach each other's abstract sockets; filesystem sockets are untouched).
// A fence that is not required keeps the ruleset it always had, so a laptop's
// own commands are unchanged.
func fenceScope(f *Fence, abi int) (scoped uint64, ok bool) {
	if !f.Require {
		return 0, true
	}
	if abi < abstractScopeABI {
		return 0, false
	}
	return unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET, true
}

// netConnectABI is the first Landlock ABI that can limit TCP connects by port
// (Linux 6.7).
const netConnectABI = 4

// fenceNet is the Landlock network access a fence handles and whether this
// kernel can give it. ONLY A REQUIRED FENCE WITH A PORT LIST LIMITS: handling
// TCP connect with no rule for a port refuses that port, so a ruleset that
// handled it without a list would cut a chat off the network entirely. A fence
// without a list keeps the ruleset it always had.
func fenceNet(f *Fence, abi int) (handled uint64, ok bool) {
	if !f.limitsPorts() {
		return 0, true
	}
	if abi < netConnectABI {
		return 0, false
	}
	return unix.LANDLOCK_ACCESS_NET_CONNECT_TCP, true
}

// landlockRuleNetPort is the rule type that names one TCP port
// (LANDLOCK_RULE_NET_PORT); golang.org/x/sys has the path rule only.
const landlockRuleNetPort = 2

// landlockNetPortAttr is struct landlock_net_port_attr.
type landlockNetPortAttr struct {
	Allowed_access uint64
	Port           uint64
}

// allowPorts lets the ruleset's commands connect to each port in the list.
func allowPorts(ruleset int, ports []int) error {
	for _, port := range ports {
		rule := landlockNetPortAttr{Allowed_access: unix.LANDLOCK_ACCESS_NET_CONNECT_TCP, Port: uint64(port)}
		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset),
			landlockRuleNetPort, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		if err := errnoErr(errno); err != nil {
			return errors.New("allow port " + strconv.Itoa(port) + ": " + err.Error())
		}
	}
	return nil
}

// fenceLandlockRules reads anywhere and writes only where the fence says.
func fenceLandlockRules(f *Fence) error {
	abi := landlockABI()
	write := writeAccess(abi)
	scoped, ok := fenceScope(f, abi)
	if !ok {
		return ErrFenceRequired
	}
	net, ok := fenceNet(f, abi)
	if !ok {
		return ErrFenceRequired
	}
	fd, err := createRulesetNet(readAccess|write, net, scoped)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if net != 0 {
		if err := allowPorts(fd, f.ConnectPorts); err != nil {
			return err
		}
	}
	rules := map[string]uint64{"/": readAccess, "/dev": readAccess | write, f.Root: readAccess | write,
		f.Tmp: readAccess | write, f.Cache: readAccess | write}
	if !fenceSharesTmp(f) {
		rules[tmpHome] = readAccess | write
	}
	for _, p := range f.Writable {
		rules[p] = readAccess | write
	}
	for path, access := range rules {
		if err := allow(fd, path, access); err != nil {
			if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
				continue
			}
			return errors.New("limit " + filepath.Clean(path) + ": " + err.Error())
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	_, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(fd), 0, 0)
	return errnoErr(errno)
}

// fileAccess is the part of an access mask Landlock accepts on a file; the
// directory rights are refused there.
const fileAccess = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE |
	unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV

// fileRead is what reading a file needs: its bytes, or running it.
const fileRead = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE

// fenceLandlockOnly is the whole fence from Landlock alone. Landlock only
// grants, so a path is kept from being read by granting everything AROUND it
// ([avoiding]). Listing a folder stays open everywhere, so a hidden folder's
// names can be seen and its files cannot be opened. The repository's hooks
// and config are kept read-only the same way when the git folder is outside
// the checkout (a worktree's); the checkout's own .git, and its .codeaf, are
// written like the rest of the checkout, which [FencePartialLine] says.
func fenceLandlockOnly(f *Fence) error {
	abi := landlockABI()
	write := writeAccess(abi)
	scoped, ok := fenceScope(f, abi)
	if !ok {
		return ErrFenceRequired
	}
	net, ok := fenceNet(f, abi)
	if !ok {
		return ErrFenceRequired
	}
	fd, err := createRulesetNet(readAccess|write, net, scoped)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if net != 0 {
		if err := allowPorts(fd, f.ConnectPorts); err != nil {
			return err
		}
	}
	rules := map[string]uint64{"/": unix.LANDLOCK_ACCESS_FS_READ_DIR}
	add := func(p string, access uint64) { rules[p] |= access }
	for _, p := range f.ReadGrants {
		add(p, fileRead)
	}
	for _, p := range []string{"/dev", tmpHome, f.Root, f.Tmp, f.Cache} {
		add(p, readAccess|write)
	}
	for _, w := range f.Writable {
		var keep []string
		for _, ro := range f.ReadOnly {
			if within(ro, w) && !within(ro, f.Root) {
				keep = append(keep, ro)
			}
		}
		if len(keep) == 0 {
			add(w, readAccess|write)
			continue
		}
		for p := range avoiding(w, keep) {
			add(p, readAccess|write)
		}
	}
	// The closed folders win over every grant ([Fence.outsideClosure]); only
	// listing stays open everywhere, as it always has.
	granted := map[string]uint64{}
	for p, access := range rules {
		if p == "/" {
			granted[p] |= access
			continue
		}
		for _, q := range f.outsideClosure(p) {
			granted[q] |= access
		}
	}
	for path, access := range granted {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			access &= fileAccess
		}
		if err := allow(fd, path, access); err != nil {
			if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EACCES) {
				continue
			}
			return errors.New("limit " + filepath.Clean(path) + ": " + err.Error())
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	_, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(fd), 0, 0)
	return errnoErr(errno)
}
