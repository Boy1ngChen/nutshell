// Layer 2 (tools): key makes a new SSH key and registers it at its places.
// The tests run in a temporary HOME with the real ssh-keygen and fake ssh,
// gh, zenity and systemctl on PATH; the fake ssh keeps each host's state
// (authorized_keys, known host key, password, the methods it offers) in a
// folder of its own and logs every call with its options, whether it had
// SSH_ASKPASS, and whether it ran in a new session. TestKeyNew: a new key
// is made 0600 and registered over ssh with one password from the dialog;
// the password reaches nothing nutshell prints or logs; an authorized_keys
// without a final newline keeps its old line and gets the new key on a line
// of its own; a second run is unchanged and appends nothing; an existing
// path is a conflict naming key authorize and is left as it was; without
// ssh-keygen or ssh each command names the program and its package and
// writes nothing.
// TestKeyPlaces: the outcome of each kind of place (unknown and changed
// host keys, of the place and of its jump host, unreachable, keys only, a
// jump that denies, a forge without a shell, another identity or one that
// cannot be expanded, a key with a passphrase, a wrong password, no dialog,
// also in a dry run, the --terminal flag, GitHub with and without the
// scope, ssh.github.com) and that --dry-run writes nothing and registers
// nothing.
// Run go test -run '^TestKey(New|Places)$'.
package cmd

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// fakeSSH is ssh as the key tests need it. Each host is a folder under
// $FAKE/hosts; files there set what it does: hostname, user, jump and
// identity (more identityfile lines) for -G; known (its host key is
// known), changed (its host key changed), unreachable, methods (what a
// denial names), password, forge (exits 1 after a login), accept (a jump
// that lets this machine in); home/.ssh/authorized_keys holds its keys. A
// login with -i passes only with IdentitiesOnly, IdentityAgent=none and
// BatchMode set. The password run calls $SSH_ASKPASS (or reads
// $FAKE/typed with --terminal), and on the right password runs the
// command it was given through sh in the host's home, as a login shell
// would.
const fakeSSH = `F=$FAKE
mode=check id= login= opts=
while [ $# -gt 0 ]; do
  case "$1" in
  -G) mode=G; shift ;;
  -T) shift ;;
  -i) id=$2; shift 2 ;;
  -l) login=$2; shift 2 ;;
  -o) opts="$opts $2"; shift 2 ;;
  *) break ;;
  esac
done
dest=$1; shift; cmd="$*"
host=${dest#ssh://}; host=${host#*@}; host=${host%:*}
H=$F/hosts/$host
sid() { cut -d' ' -f6 /proc/$1/stat 2>/dev/null || ps -o sess= -p $1 | tr -d ' '; }
session=same; [ "$(sid $$)" = "$(sid $PPID)" ] || session=new
case "$opts" in *PubkeyAuthentication=no*) mode=password ;; esac
printf '%s\n' "$mode $dest askpass=${SSH_ASKPASS:+set} session=$session login=$login opts=$opts cmd=$cmd" >> $F/calls
echo "$mode $dest require=$SSH_ASKPASS_REQUIRE display=$DISPLAY$WAYLAND_DISPLAY" >> $F/env
if [ $mode = G ]; then
  echo "hostname $(cat $H/hostname 2>/dev/null || echo $host)"
  echo "user $(cat $H/user 2>/dev/null || echo me)"
  echo "port 22"
  [ -e $H/jump ] && echo "proxyjump $(cat $H/jump)"
  echo "identityfile $id"
  [ -e $H/identity ] && sed 's/^/identityfile /' $H/identity
  exit 0
fi
[ -e $H/unreachable ] && { echo "ssh: Could not resolve hostname $host: Name or service not known" >&2; exit 255; }
if [ -e $H/jump ]; then
  J=$F/hosts/$(cat $H/jump | sed 's/^.*@//; s/:.*//')
  [ -e $J/known ] || { echo "Host key verification failed." >&2; exit 255; }
  [ -e $J/accept ] || { echo "Permission denied (publickey)." >&2; exit 255; }
fi
if [ ! -e $H/known ]; then
  [ -e $H/changed ] && echo "@@@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @@@" >&2
  [ -e $H/changed ] || echo "No ED25519 host key is known for $host and you have requested strict checking." >&2
  echo "Host key verification failed." >&2; exit 255
fi
deny() { echo "$(cat $H/user 2>/dev/null || echo me)@$host: Permission denied ($(cat $H/methods 2>/dev/null || echo publickey))." >&2; exit 255; }
if [ $mode = password ]; then
  if [ -n "$SSH_ASKPASS" ]; then answer=$("$SSH_ASKPASS" "me@$host's password: ") || answer=
  else answer=$(cat $F/typed 2>/dev/null); fi
  [ -n "$answer" ] && [ "$answer" = "$(cat $H/password 2>/dev/null)" ] || { echo "Permission denied, please try again." >&2; deny; }
  mkdir -p $H/home; cd $H/home && HOME=$H/home sh -c "$cmd"; exit $?
fi
[ -z "$id" ] && { [ -e $H/accept ] && exit 0; deny; }
case "$opts" in *IdentitiesOnly=yes*IdentityAgent=none*BatchMode=yes*) ;; *) deny ;; esac
# BatchMode cannot ask for a passphrase.
ssh-keygen -y -P "" -f "$id" >/dev/null 2>&1 || deny
if [ -n "$id" ] && grep -qxF "$(cat $id.pub)" $H/home/.ssh/authorized_keys 2>/dev/null; then
  if [ $host = github.com ] || [ $host = ssh.github.com ]; then
    [ "$login" = git ] || deny
    echo "Hi $(cat $F/hosts/github.com/account)! You've successfully authenticated, but GitHub does not provide shell access." >&2; exit 1
  fi
  [ -e $H/forge ] && { echo "Disallowed command" >&2; exit 1; }
  exit 0
fi
deny
`

// fakeKeyGH answers gh auth status from $FAKE/gh_status and adds a key to
// the github.com host's authorized_keys.
const fakeKeyGH = `echo "gh $*" >> $FAKE/calls
case "$1 $2" in
"auth status") cat $FAKE/gh_status ;;
"ssh-key add") mkdir -p $FAKE/hosts/github.com/home/.ssh; cat "$3" >> $FAKE/hosts/github.com/home/.ssh/authorized_keys ;;
esac
`

// keyFakes puts the fakes on PATH and returns $FAKE. The dialog answers
// $FAKE/answer; DISPLAY comes from the fake systemctl.
func keyFakes(t *testing.T) string {
	t.Helper()
	fake := t.TempDir()
	bin := fake + "/bin"
	scripts := map[string]string{"ssh": fakeSSH, "gh": fakeKeyGH,
		"zenity":    `echo "zenity $*" >> $FAKE/calls; [ -e $FAKE/answer ] || exit 1; cat $FAKE/answer`,
		"systemctl": `echo DISPLAY=:7`}
	for name, body := range scripts {
		writeFile(t, bin+"/"+name, "#!/bin/sh\n"+body)
		os.Chmod(bin+"/"+name, 0755)
	}
	// Only the fakes and the few real programs the tests need: a real
	// dialog program must never be found.
	for _, name := range []string{"sh", "ssh-keygen", "cat", "grep", "sed", "cut", "tr", "ps", "mkdir", "tail", "sleep"} {
		found, err := lookReal(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(found, bin+"/"+name); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, fake+"/calls", "")
	t.Setenv("FAKE", fake)
	t.Setenv("PATH", bin)
	for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	return fake
}

// host gives a fake host its files.
func host(t *testing.T, fake, name string, files map[string]string) {
	t.Helper()
	os.MkdirAll(fake+"/hosts/"+name, 0755)
	for file, content := range files {
		writeFile(t, fake+"/hosts/"+name+"/"+file, content)
	}
}

func calls(t *testing.T, fake string) string {
	t.Helper()
	return readFile(fake + "/calls")
}

func TestKeyNew(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	fake := keyFakes(t)
	host(t, fake, "box", map[string]string{"known": "", "methods": "publickey,password,keyboard-interactive", "password": "PASSWORD-MARKER",
		"home/.ssh/authorized_keys": "ssh-ed25519 OLDKEY old@elsewhere"})
	writeFile(t, fake+"/answer", "PASSWORD-MARKER")

	got, text := botRun(t, 0, "", "key", "new", "~/.ssh/id_box", "--at", "box")
	info, err := os.Stat(home + "/.ssh/id_box")
	if err != nil || info.Mode().Perm() != 0600 || got["status"] != "changed" {
		t.Fatalf("new: %v %s", err, text)
	}
	public := strings.TrimSpace(readFile(home + "/.ssh/id_box.pub"))
	if got["public_key"] != public || !strings.HasPrefix(got["fingerprint"].(string), "256 SHA256:") ||
		mustJSON(got["places"]) != `[{"host":"box","outcome":"changed"}]` {
		t.Errorf("new: %s", text)
	}
	if want := "ssh-ed25519 OLDKEY old@elsewhere\n" + public + "\n"; readFile(fake+"/hosts/box/home/.ssh/authorized_keys") != want {
		t.Errorf("authorized_keys:\n%s", readFile(fake+"/hosts/box/home/.ssh/authorized_keys"))
	}
	log := calls(t, fake)
	script := `exec sh -c 'umask 077; mkdir -p ~/.ssh; key=$(cat); f=~/.ssh/authorized_keys; grep -qxF "$key" "$f" 2>/dev/null && exit 0; ` +
		`if [ -s "$f" ] && [ -n "$(tail -c1 "$f")" ]; then echo >> "$f"; fi; printf "%s\n" "$key" >> "$f"'`
	for _, want := range []string{
		"password box askpass=set session=new login= opts= StrictHostKeyChecking=yes PubkeyAuthentication=no IdentityAgent=none " +
			"PreferredAuthentications=password NumberOfPasswordPrompts=1 ControlMaster=no ControlPath=none ConnectTimeout=10 " +
			"RemoteCommand=none ClearAllForwardings=yes PermitLocalCommand=no cmd=" + script + "\n",
		"check box askpass= session=new login= opts= IdentitiesOnly=yes IdentityAgent=none BatchMode=yes StrictHostKeyChecking=yes " +
			"UpdateHostKeys=no ControlMaster=no ControlPath=none ConnectTimeout=10 RemoteCommand=none ClearAllForwardings=yes PermitLocalCommand=no cmd=true\n",
		"G box askpass= session=same login= opts= cmd=\n",
		"zenity --entry --hide-text --title nutshell --text me@box's password: "} {
		if !strings.Contains(log, want) {
			t.Errorf("calls lack\n%s\nin\n%s", want, log)
		}
	}
	if n := strings.Count(log, "zenity "); n != 1 {
		t.Errorf("%d dialogs, want 1", n)
	}
	if strings.Contains(text, "MARKER") || strings.Contains(text, "PRIVATE") {
		t.Errorf("output: %s", text)
	}
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"
	if l := readFile(state); strings.Contains(l, "MARKER") || !strings.Contains(l, `"tool":"key"`) {
		t.Errorf("log: %s", l)
	}

	// Again: unchanged, nothing appended, no password asked.
	writeFile(t, fake+"/calls", "")
	if got, text := botRun(t, 0, "", "key", "authorize", "~/.ssh/id_box", "--at", "box"); got["status"] != "unchanged" ||
		strings.Contains(calls(t, fake), "password ") {
		t.Errorf("again: %s\n%s", text, calls(t, fake))
	}
	if strings.Count(readFile(fake+"/hosts/box/home/.ssh/authorized_keys"), public) != 1 {
		t.Error("appended twice")
	}

	// An existing key is never replaced.
	before := readFile(home + "/.ssh/id_box")
	if got, text := botRun(t, 3, "", "key", "new", "~/.ssh/id_box", "--at", "box"); got["status"] != "conflict" ||
		!strings.Contains(text, "nutshell key authorize ~/.ssh/id_box --at box") || readFile(home+"/.ssh/id_box") != before {
		t.Errorf("existing: %s", text)
	}
	for _, bad := range [][]string{{"key", "new", "~/.ssh/x"}, {"key", "new", "relative", "--at", "box"}, {"key", "authorize", "~/.ssh/none", "--at", "box"},
		{"key", "new", "~/.ssh/a b", "--at", "box"}, {"key", "rotate"}} {
		if got, text := botRun(t, 1, "", bad...); got["error"] == nil {
			t.Errorf("%v: %s", bad, text)
		}
	}

	// Without ssh, then without ssh-keygen too, every command names the missing
	// program and the package to install before it writes anything.
	bin := fake + "/bin"
	for _, gone := range []string{"ssh", "ssh-keygen"} {
		if err := os.Remove(bin + "/" + gone); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"key", "new", "~/.ssh/fresh/id", "--at", "box"}, {"key", "new", "~/.ssh/fresh/id", "--at", "box", "--dry-run"},
			{"key", "authorize", "~/.ssh/id_box", "--at", "box", "--dry-run"}} {
			got, text := botRun(t, 1, "", args...)
			e, _ := got["error"].(map[string]any)
			if msg, _ := e["message"].(string); !strings.HasPrefix(msg, gone+" is not installed: install the OpenSSH client") {
				t.Errorf("%v without %s: %s", args, gone, text)
			}
		}
		if _, err := os.Lstat(home + "/.ssh/fresh"); err == nil {
			t.Errorf("without %s, key new made its folder", gone)
		}
	}
}

func TestKeyPlaces(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	fake := keyFakes(t)
	pw := map[string]string{"known": "", "methods": "publickey,password", "password": "pw"}
	host(t, fake, "fresh", nil)
	host(t, fake, "moved", map[string]string{"changed": ""})
	host(t, fake, "gone", map[string]string{"unreachable": ""})
	host(t, fake, "keysonly", map[string]string{"known": ""})
	host(t, fake, "jump", map[string]string{"known": "", "methods": "publickey"})
	host(t, fake, "inner", map[string]string{"known": "", "jump": "me@jump:2222", "methods": "publickey,password", "password": "pw"})
	host(t, fake, "forge", map[string]string{"known": "", "forge": ""})
	host(t, fake, "both", map[string]string{"known": "", "identity": "%d/.ssh/id_old\n%C\n", "methods": "publickey,password", "password": "pw"})
	host(t, fake, "jumpnew", nil)
	host(t, fake, "jumpmoved", map[string]string{"changed": ""})
	host(t, fake, "behindnew", map[string]string{"known": "", "jump": "jumpnew", "methods": "publickey,password", "password": "pw"})
	host(t, fake, "behindmoved", map[string]string{"known": "", "jump": "jumpmoved", "methods": "publickey,password", "password": "pw"})
	host(t, fake, "wrong", map[string]string{"known": "", "methods": "publickey,password", "password": "other"})
	host(t, fake, "github.com", map[string]string{"known": "", "user": "me", "account": "octo"})
	host(t, fake, "ghalias", map[string]string{"known": "", "hostname": "ssh.github.com"})
	writeFile(t, home+"/.ssh/id_old", "PRIVATE\n")
	writeFile(t, fake+"/answer", "not it")
	if got, text := botRun(t, 0, "", "key", "new", "~/.ssh/k", "--at", "fresh", "--at", "moved", "--at", "gone", "--at", "keysonly",
		"--at", "inner", "--at", "wrong"); got["status"] != "pending" {
		t.Fatalf("places: %s", text)
	}
	public := readFile(home + "/.ssh/k.pub")
	// The forge and the place with another identity accept the key once
	// it is in their authorized_keys.
	for _, h := range []string{"forge", "both"} {
		writeFile(t, fake+"/hosts/"+h+"/home/.ssh/authorized_keys", public)
	}
	writeFile(t, fake+"/calls", "")
	writeFile(t, fake+"/answer", "pw")
	got, text := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "fresh", "--at", "moved", "--at", "gone", "--at", "keysonly",
		"--at", "inner", "--at", "forge", "--at", "both", "--at", "wrong", "--at", "behindnew", "--at", "behindmoved")
	pending := mustJSON(got["pending"])
	for _, want := range []string{
		`{"id":"key:host-key:fresh","need":"accept the host key for fresh after checking its fingerprint"}`,
		`{"id":"key:host-key:moved","need":"the host key of moved has changed since it was recorded: find out why before trusting it"}`,
		`{"id":"key:authorize:~/.ssh/k:gone","need":"cannot reach gone: ssh: Could not resolve hostname gone: Name or service not known"}`,
		`{"id":"key:authorize:~/.ssh/k:keysonly","need":"keysonly accepts keys only: add ~/.ssh/k.pub where its keys are managed (for a forge, its web settings)"}`,
		`{"id":"key:authorize:~/.ssh/k:inner","need":"authorize at the jump host me@jump:2222 first: nutshell key authorize ~/.ssh/k --at me@jump:2222"}`,
		`{"id":"key:unproven:~/.ssh/k:both","need":"the check cannot prove it: ssh would also offer ~/.ssh/id_old, %C; confirm by hand that ~/.ssh/k ` +
			`logs in at both, then run nutshell done secret:authorize:~/.ssh/k:both --manifest \u003cfile\u003e"}`,
		`{"id":"key:host-key:jumpnew","need":"accept the host key for behindnew's jump host jumpnew after checking its fingerprint"}`,
		`{"id":"key:host-key:jumpmoved","need":"the host key of the jump host jumpmoved has changed since it was recorded: find out why before trusting it"}`,
		`{"id":"key:authorize:~/.ssh/k:wrong","need":"me@wrong: Permission denied (publickey,password). For the user to run in their own terminal on this machine, ` +
			`never by the agent: nutshell key authorize ~/.ssh/k --at wrong --terminal (if nobody saw a password dialog, or it was the wrong password)"}`} {
		if !strings.Contains(pending, want) {
			t.Errorf("pending lacks\n%s\nin\n%s", want, pending)
		}
	}
	if !strings.Contains(mustJSON(got["places"]), `{"host":"forge","outcome":"unchanged"}`) {
		t.Errorf("forge: %s", text)
	}
	log := calls(t, fake)
	for _, want := range []string{"check ssh://me@jump:2222 askpass= session=new"} {
		if !strings.Contains(log, want) {
			t.Errorf("calls lack %s:\n%s", want, log)
		}
	}
	for _, place := range []string{"fresh", "moved", "gone", "keysonly", "inner", "behindnew", "behindmoved"} {
		if strings.Contains(log, "password "+place+" ") {
			t.Errorf("a password run at %s", place)
		}
	}
	if strings.Contains(log, "UpdateHostKeys") == false || strings.Contains(log, "check fresh askpass=set") {
		t.Errorf("checks: %s", log)
	}

	// A check never reaches a desktop: a jump host's own ssh, which gets
	// none of the -o options, finds no display and no askpass to fall
	// back on.
	t.Setenv("DISPLAY", ":9")
	writeFile(t, fake+"/env", "")
	botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "inner", "--dry-run")
	for _, line := range strings.Split(strings.TrimSpace(readFile(fake+"/env")), "\n") {
		if strings.HasPrefix(line, "check ") && !strings.HasSuffix(line, " require=never display=") {
			t.Errorf("check environment: %s", line)
		}
	}
	os.Unsetenv("DISPLAY")

	// A key with a passphrase cannot log in without a prompt: registered,
	// then reported unproven, never unchanged.
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "a phrase", "-f", home+"/.ssh/locked").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	host(t, fake, "lockbox", map[string]string{"known": "", "methods": "publickey,password", "password": "pw"})
	if got, text := botRun(t, 0, "", "key", "authorize", "~/.ssh/locked", "--at", "lockbox"); !strings.Contains(mustJSON(got["pending"]),
		`"id":"key:unproven:~/.ssh/locked:lockbox","need":"the check cannot prove it: ~/.ssh/locked needs a passphrase`) {
		t.Errorf("passphrase: %s", text)
	}

	// No dialog program: no password run, the terminal hint at once, in a
	// dry run too.
	writeFile(t, fake+"/calls", "")
	os.Remove(fake + "/bin/zenity")
	if got, _ := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "wrong", "--dry-run"); !strings.Contains(mustJSON(got["pending"]), "--terminal") {
		t.Errorf("dry run without a dialog: %v", got)
	}
	if got, _ := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "wrong"); !strings.Contains(mustJSON(got["pending"]), "--terminal") ||
		strings.Contains(calls(t, fake), "password wrong") {
		t.Errorf("no dialog: %s", calls(t, fake))
	}
	// --terminal: ssh asks on the user's terminal, in nutshell's session.
	writeFile(t, fake+"/typed", "other")
	writeFile(t, fake+"/calls", "")
	if got, text := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "wrong", "--terminal"); got["status"] != "changed" ||
		!strings.Contains(calls(t, fake), "password wrong askpass= session=same") {
		t.Errorf("terminal: %s\n%s", text, calls(t, fake))
	}

	// GitHub: no scope, then the scope; the check logs in as git.
	writeFile(t, fake+"/gh_status", "github.com\n  ✓ Logged in to github.com account octo (keyring)\n  - Active account: true\n  - Token scopes: 'gist', 'repo'\n")
	if got, _ := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "github.com"); !strings.Contains(mustJSON(got["pending"]),
		`{"id":"key:gh-scope","need":"run gh auth refresh -h github.com -s admin:public_key"}`) {
		t.Errorf("no scope: %v", got)
	}
	writeFile(t, fake+"/gh_status", "github.com\n  ✓ Logged in to github.com account octo (keyring)\n  - Active account: true\n  - Token scopes: 'repo', 'write:public_key'\n")
	writeFile(t, fake+"/calls", "")
	if got, text := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "github.com"); got["status"] != "changed" ||
		mustJSON(got["places"]) != `[{"account":"octo","host":"github.com","outcome":"changed"}]` ||
		!strings.Contains(calls(t, fake), "gh ssh-key add "+home+"/.ssh/k.pub --title k@") || !strings.Contains(calls(t, fake), "login=git") {
		t.Errorf("github: %s\n%s", text, calls(t, fake))
	}
	host(t, fake, "ghalias", map[string]string{"home/.ssh/authorized_keys": public})
	if got, text := botRun(t, 0, "", "key", "authorize", "~/.ssh/k", "--at", "ghalias"); got["status"] != "unchanged" ||
		!strings.Contains(calls(t, fake), "check ghalias askpass= session=new login=git") {
		t.Errorf("ssh.github.com: %s", text)
	}

	// --dry-run: reports what the real run would, status and outcome alike
	// "changed", says how in "would", writes and registers nothing.
	os.WriteFile(fake+"/bin/zenity", []byte("#!/bin/sh\necho \"zenity $*\" >> $FAKE/calls; cat $FAKE/answer\n"), 0755)
	host(t, fake, "later", pw)
	writeFile(t, fake+"/calls", "")
	before := treeHash(t, "", home, fake+"/hosts")
	if got, text := botRun(t, 0, "", "key", "new", "~/.ssh/k2", "--at", "later", "--dry-run"); got["status"] != "changed" || mustJSON(got["places"]) !=
		`[{"host":"later","outcome":"changed","would":"append over ssh, asking one password"}]` {
		t.Errorf("dry run: %s", text)
	}
	if treeHash(t, "", home, fake+"/hosts") != before || strings.Contains(calls(t, fake), "password ") ||
		strings.Contains(calls(t, fake), "zenity") {
		t.Errorf("dry run wrote or asked: %s", calls(t, fake))
	}
}
