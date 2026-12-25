// Layer 2 (tools) lists the logins and keys to make again with secret, in a
// temporary HOME with fake gh, codex and claude on PATH whose answers each
// test sets. TestSecretExport: every gh account (both of gh's output forms,
// a failing login and two accounts on one host too), codex and claude when
// installed, and each SSH key by its path, with the places of ~/.ssh/config
// that use it, merged the way ssh merges blocks (a Host * default, a Match
// host block on the HostName, a Match exec block skipped and named, an
// Include read in place, a host with no IdentityFile under the default key,
// %h expanded and an unknown token named, a key outside ~/.ssh, a key
// without .pub marked public false, a .pub alone as a key an agent holds,
// a ProxyJump and a ProxyCommand); a lone .pub is not listed; a private
// key's content never reaches the output or the log (export copies this
// output into the manifest); nothing is written. TestSecretApply: on a
// second machine a login that does not work is pending until it works, of
// two gh accounts on one host only the one not logged in; a missing key is
// pending until its file exists, naming nutshell key new with every host;
// each place is pending until a fake ssh lets the key alone log in (GitHub
// as git), which nutshell done refuses to mark, while a place where ssh
// would offer another existing key, and a key an agent holds, are manual
// entries nutshell done clears; a bad section fails; without gh the section waits
// for need, in plan and in a direct apply; apply writes nothing.
// Run go test -run '^TestSecret(Export|Apply)$'.
package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeLogins puts gh, codex and claude on PATH; each prints the file
// <name>.out in the returned folder and exits with <name>.rc (1 when it is
// missing), so a test logs them in and out by writing those files.
func fakeLogins(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"gh", "codex", "claude"} {
		writeFile(t, dir+"/"+name, "#!/bin/sh\ncat "+dir+"/"+name+".out 2>/dev/null\nexit $(cat "+dir+"/"+name+".rc 2>/dev/null || echo 1)\n")
		os.Chmod(dir+"/"+name, 0755)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir
}

// logIn sets what a fake prints and its exit code.
func logIn(t *testing.T, dir, name, out string, rc int) {
	t.Helper()
	writeFile(t, dir+"/"+name+".out", out)
	writeFile(t, dir+"/"+name+".rc", fmt.Sprint(rc))
}

func TestSecretExport(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	fakes := fakeLogins(t)
	logIn(t, fakes, "gh", "github.com\n  ✓ Logged in to github.com account me (GH_TOKEN)\n  ✓ Logged in to github.com account me (keyring)\n"+
		"  ✓ Logged in to github.com account second (keyring)\n"+
		"old.example.invalid\n  ✓ Logged in to old.example.invalid as legacy (oauth_token)\n"+
		"ghe.example.invalid\n  X Failed to log in to ghe.example.invalid account work (keyring)\n", 0)
	logIn(t, fakes, "claude", `{"loggedIn": false}`, 1) // installed, so listed
	for _, key := range []string{"id_main", "id_box", "id_gh", "id_ed25519", "lab", "inner.key", "id_tab"} {
		writeFile(t, home+"/.ssh/"+key, "PRIVATE-KEY-MARKER\n")
		writeFile(t, home+"/.ssh/"+key+".pub", "ssh-ed25519 AAAA me@old\n")
	}
	writeFile(t, home+"/.ssh/aws.pem", "PRIVATE-KEY-MARKER\n")
	writeFile(t, home+"/.ssh/cloud.pem", "PRIVATE-KEY-MARKER\n")
	writeFile(t, home+"/.ssh/my key", "PRIVATE-KEY-MARKER\n")
	writeFile(t, home+"/.ssh/my key.pub", "ssh-ed25519 FFFF me@old\n")
	writeFile(t, home+"/keys/far.pem", "PRIVATE-KEY-MARKER\n")
	writeFile(t, home+"/.ssh/lonely.pub", "ssh-ed25519 CCCC someone\n")
	writeFile(t, home+"/.ssh/vault.pub", "ssh-ed25519 EEEE in a password manager\n")
	writeFile(t, home+"/.ssh/config", "Include extra\nHost github.com\n  IdentityFile ~/.ssh/id_main\n"+
		"Host box box-alias\n  HostName 192.0.2.7\n  identityfile=%d/.ssh/id_box\n  User me\n  Port 2222\n"+
		"Match host github.com\n  IdentityFile ~/.ssh/id_gh\nMatch exec \"true\"\n  IdentityFile ~/.ssh/id_box\n"+
		"Host *.corp\n  IdentityFile ~/.ssh/id_main\nHost bastion\n  IdentityFile ~/.ssh/aws.pem\n"+
		"Host gone\n  IdentityFile ~/.ssh/missing.pem\nHost far\n  Include dirinc dangling sub\n  User late\n  IdentityFile ~/keys/far.pem\nHost plain\n  User me\n"+
		"Match host 192.0.2.*\n  IdentityFile ~/.ssh/lab\n"+
		"Host inner\n  ProxyJump box\n  IdentityFile ~/.ssh/%h.key\n  IdentityFile ~/.ssh/%C\n"+
		"Host vault\n  IdentityFile ~/.ssh/vault.pub\n  ProxyCommand nc %h %p\n"+
		"Host\ttabbed\n\tIdentityFile\t~/.ssh/id_tab\nHost commented # prod\n  HostName 192.0.2.9  # lab\n  IdentityFile \"~/.ssh/id_tab\" # x\n"+
		"Host *.example\n  IdentityFile ~/.ssh/cloud.pem\nHost fe80::1\n  IdentityFile ~/.ssh/id_main\n"+
		"Host jumpy\n  ProxyJump none\n  ProxyCommand nc %h %p\n  HostName %h.example.invalid\n  IdentityFile ~/.ssh/id_box\n"+
		"Match host jumpy.example.invalid\n  IdentityFile ~/.ssh/id_tab\n"+
		"Host *\n  User fallback\n")
	writeFile(t, home+"/.ssh/extra", "Host hidden\n  IdentityFile ~/.ssh//id_main\n")
	// Included under Host far after what cannot be read (skipped): its
	// blocks apply only to far, its User comes before the one after the
	// Include, and the IdentityFile after it is far's again.
	writeFile(t, home+"/.ssh/sub", "Host neverhit\n  IdentityFile ~/.ssh/id_tab\nHost far\n  User included\n")
	os.Mkdir(home+"/.ssh/dirinc", 0755)
	os.Symlink(home+"/nowhere", home+"/.ssh/dangling")

	before := treeHash(t, os.Getenv("XDG_STATE_HOME"), home)
	got, text := botRun(t, 0, "", "secret", "export")
	if treeHash(t, os.Getenv("XDG_STATE_HOME"), home) != before {
		t.Error("export wrote")
	}
	// mustJSON of what botRun decoded writes keys in alphabetical order.
	if want := `[{"account":"me","host":"github.com","tool":"gh"},{"account":"second","host":"github.com","tool":"gh"},` +
		`{"account":"legacy","host":"old.example.invalid","tool":"gh"},{"account":"work","host":"ghe.example.invalid","tool":"gh"},` +
		`{"tool":"codex"},{"tool":"claude"}]`; mustJSON(got["logins"]) != want {
		t.Errorf("logins: %s", mustJSON(got["logins"]))
	}
	box := `"hostname":"192.0.2.7","port":"2222","user":"me"}`
	lab := `{"host":"commented","hostname":"192.0.2.9","user":"fallback"}`
	want := `[{"hosts":[{"host":"bastion","user":"fallback"}],"path":"~/.ssh/aws.pem","public":false},` +
		`{"hosts":[],"path":"~/.ssh/cloud.pem","public":false},` +
		`{"hosts":[{"host":"box",` + box + `,{"host":"box-alias",` + box + `,{"host":"jumpy","hostname":"jumpy.example.invalid","user":"fallback"}],"path":"~/.ssh/id_box"},` +
		`{"hosts":[{"host":"plain","user":"me"}],"path":"~/.ssh/id_ed25519"},` +
		`{"hosts":[{"host":"github.com","user":"fallback"}],"path":"~/.ssh/id_gh"},` +
		`{"hosts":[{"host":"hidden","user":"fallback"},{"host":"github.com","user":"fallback"}],"path":"~/.ssh/id_main"},` +
		`{"hosts":[{"host":"tabbed","user":"fallback"},` + lab + `,{"host":"jumpy","hostname":"jumpy.example.invalid","user":"fallback"}],"path":"~/.ssh/id_tab"},` +
		`{"hosts":[{"host":"inner","proxyjump":"box","user":"fallback"}],"path":"~/.ssh/inner.key"},` +
		`{"hosts":[{"host":"box",` + box + `,{"host":"box-alias",` + box + `],"path":"~/.ssh/lab"},` + // the Match comes before commented's HostName

		`{"agent":true,"hosts":[{"host":"vault","proxycommand":true,"user":"fallback"}],"path":"~/.ssh/vault.pub"},` +
		`{"hosts":[{"host":"far","user":"included"}],"path":"~/keys/far.pem","public":false}]`
	if mustJSON(got["keys"]) != want {
		t.Errorf("keys:\n got %s\nwant %s", mustJSON(got["keys"]), want)
	}
	if want := `[{"reason":"a Match block on more than host names, never evaluated; it names an IdentityFile","where":"~/.ssh/config:11"},` +
		`{"reason":"IdentityFile ~/.ssh/%C holds a token nutshell does not expand","where":"~/.ssh/config:30"},` +
		`{"reason":"Host fe80::1 is not carried: a place is one word without a colon","where":"~/.ssh/config:41"},` +
		`{"reason":"key ~/.ssh/my key is not carried: its path has a space or a shell character","where":"~/.ssh/my key"}]`; mustJSON(got["skipped"]) != want {
		t.Errorf("skipped: %s", mustJSON(got["skipped"]))
	}
	if strings.Contains(text, "MARKER") || strings.Contains(text, "AAAA") || strings.Contains(text, "nc ") {
		t.Errorf("a value reached the output: %s", text)
	}
	if log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"); strings.Contains(log, "MARKER") {
		t.Errorf("log: %s", log)
	}
	// What export writes, apply takes.
	section := mustJSON(map[string]any{"logins": got["logins"], "keys": got["keys"], "skipped": got["skipped"]})
	if _, text := botRun(t, 0, section, "secret", "apply", "--dry-run"); !strings.Contains(text, `"pending"`) {
		t.Errorf("apply of the export: %s", text)
	}
	// The whole export carries the keys and no key content.
	walkPath(t, "claude", "codex")
	fakeHome(t)
	if _, text := botRun(t, 0, "", "export"); strings.Contains(text, "MARKER") || !strings.Contains(text, `"~/.ssh/cloud.pem"`) {
		t.Errorf("whole export: %s", text)
	}
}

func TestSecretApply(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	fakes := fakeLogins(t)
	section := `{"logins":[{"tool":"gh","host":"github.com","account":"me"},{"tool":"gh","host":"github.com","account":"second"},` +
		`{"tool":"codex"},{"tool":"claude"}],` +
		`"keys":[{"path":"~/.ssh/id_main","hosts":[{"host":"github.com"},{"host":"box","hostname":"192.0.2.7","user":"me","port":"2222"}]},` +
		`{"path":"~/keys/aws.pem","public":false,"hosts":[{"host":"bastion","user":"ops"}]},` +
		`{"path":"~/.ssh/vault.pub","agent":true,"hosts":[{"host":"inner","proxyjump":"box","proxycommand":true}]}]}`
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"secret","section":`+section+`}`)
	ids := func() string {
		t.Helper()
		byTool, _ := plan(t, manifest)
		var found []string
		for _, p := range byTool["secret"].Pending {
			found = append(found, p.(map[string]any)["id"].(string))
		}
		return strings.Join(found, " ")
	}

	before := treeHash(t, os.Getenv("XDG_STATE_HOME"), home)
	got, text := botRun(t, 0, section, "secret", "apply")
	for _, need := range []string{"log in to github.com as me: gh auth login --hostname github.com",
		"make a new key ~/.ssh/id_main on this machine, never copying the old one: tell the user, then run nutshell key new ~/.ssh/id_main --at github.com --at box",
		"register ~/.ssh/id_main at box (me@192.0.2.7:2222) with nutshell key new or nutshell key authorize; secret apply checks that ssh logs in there with it alone",
		"get ~/keys/aws.pem again from where it was issued; it cannot be made new",
		"once ~/keys/aws.pem exists, it must log in at bastion (ops@bastion); secret apply checks that ssh logs in there with it alone",
		"set up the SSH agent or password manager that holds this key, and put its public key at ~/.ssh/vault.pub",
		"once ~/.ssh/vault.pub exists, authorize it at inner (inner, via box) through its ProxyCommand, then"} {
		if got["status"] != "pending" || !strings.Contains(text, need) {
			t.Errorf("apply does not say %q: %s", need, text)
		}
	}
	if treeHash(t, os.Getenv("XDG_STATE_HOME"), home) != before {
		t.Error("apply wrote")
	}
	want := "secret:login:gh:github.com:me secret:login:gh:github.com:second secret:login:codex secret:login:claude " +
		"secret:key:~/.ssh/id_main secret:authorize:~/.ssh/id_main:github.com secret:authorize:~/.ssh/id_main:box " +
		"secret:key:~/keys/aws.pem secret:authorize:~/keys/aws.pem:bastion secret:key:~/.ssh/vault.pub secret:authorize:~/.ssh/vault.pub:inner"
	if got := ids(); got != want {
		t.Errorf("before:\n got %s\nwant %s", got, want)
	}
	// Of two accounts on one host, the one not logged in stays pending;
	// claude counts as logged in by its JSON, not its exit code.
	logIn(t, fakes, "gh", "  ✓ Logged in to github.com account me (keyring)\n  X Failed to log in to github.com account second\n", 1)
	logIn(t, fakes, "codex", "Logged in using ChatGPT\n", 0)
	logIn(t, fakes, "claude", `{"loggedIn": true}`, 1)
	// Real keys without a passphrase, which a login without a prompt can use.
	for _, k := range []string{home + "/.ssh/id_main", home + "/keys/aws.pem"} {
		os.MkdirAll(filepath.Dir(k), 0700)
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", k).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	writeFile(t, home+"/.ssh/vault.pub", "ssh-ed25519 EEEE\n")
	writeFile(t, home+"/.ssh/other", "another key\n")
	// A fake ssh: -G names the key and, for bastion, ~/.ssh/other too; a
	// login works at each host listed in ok, with the isolating options.
	writeFile(t, fakes+"/ssh", "#!/bin/sh\necho \"ssh $*\" >> "+fakes+"/ssh.calls\n"+
		"if [ \"$1\" = -G ]; then echo \"hostname $4\"; echo \"identityfile $3\"; [ \"$4\" = bastion ] && echo \"identityfile ~/.ssh/other\"; exit 0; fi\n"+
		"for a; do last=$h; h=$a; done; case \"$*\" in *IdentitiesOnly=yes*IdentityAgent=none*BatchMode=yes*) ;; *) exit 255 ;; esac\n"+
		"grep -qx \"$h\" "+fakes+"/ok 2>/dev/null || grep -qx \"$last\" "+fakes+"/ok 2>/dev/null || { echo 'Permission denied (publickey).' >&2; exit 255; }\n")
	os.Chmod(fakes+"/ssh", 0755)
	writeFile(t, fakes+"/ok", "github.com\n")
	if got := ids(); got != "secret:login:gh:github.com:second secret:authorize:~/.ssh/id_main:box secret:authorize:~/keys/aws.pem:bastion "+
		"secret:authorize:~/.ssh/vault.pub:inner" {
		t.Errorf("after logging in: %s", got)
	}
	got, text = botRun(t, 0, section, "secret", "apply")
	if p := mustJSON(got["pending"]); !strings.Contains(p, `{"check":"secret apply logs in to box with only ~/.ssh/id_main","id":"secret:authorize:~/.ssh/id_main:box",`) ||
		!strings.Contains(p, `{"id":"secret:authorize:~/keys/aws.pem:bastion","manual":true,"need":"the check cannot prove it: ssh would also offer ~/.ssh/other; `+
			`confirm by hand that ~/keys/aws.pem logs in at bastion (ops@bastion), then mark it done"}`) {
		t.Errorf("checked entries: %s", text)
	}
	if !strings.Contains(readFile(fakes+"/ssh.calls"), "ssh -l git -T -i "+home+"/.ssh/id_main") &&
		!strings.Contains(readFile(fakes+"/ssh.calls"), "ssh -T -l git -i "+home+"/.ssh/id_main") {
		t.Errorf("github check: %s", readFile(fakes+"/ssh.calls"))
	}
	// The checked entry is not the agent's to mark; the manual ones are.
	callJSON(t, 1, "done", "secret:authorize:~/.ssh/id_main:box", "--manifest", manifest)
	logIn(t, fakes, "gh", "  ✓ Logged in to github.com account me\n  ✓ Logged in to github.com account second\n", 0)
	for _, id := range []string{"secret:authorize:~/keys/aws.pem:bastion", "secret:authorize:~/.ssh/vault.pub:inner"} {
		callJSON(t, 0, "done", id, "--manifest", manifest)
	}
	if got := ids(); got != "secret:authorize:~/.ssh/id_main:box" {
		t.Errorf("after done: %s", got)
	}
	writeFile(t, fakes+"/ok", "github.com\nbox\n")
	if byTool, _ := plan(t, manifest); byTool["secret"].State != "done" {
		t.Errorf("after the key logs in at box: %+v", byTool["secret"])
	}

	// A key with a passphrase: no login without a prompt can use it, so its
	// place is a manual entry, which nutshell done clears.
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "a phrase", "-f", home+"/.ssh/locked").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	locked := t.TempDir() + "/nutshell.json"
	writeManifest(t, locked, `{"tool":"secret","section":{"logins":[],"keys":[{"path":"~/.ssh/locked","hosts":[{"host":"lockbox"}]}]}}`)
	byTool, _ := plan(t, locked)
	if p := mustJSON(byTool["secret"].Pending); !strings.Contains(p, `"id":"secret:authorize:~/.ssh/locked:lockbox","manual":true,`+
		`"need":"the check cannot prove it: ~/.ssh/locked needs a passphrase`) {
		t.Errorf("passphrase key: %s", p)
	}
	callJSON(t, 0, "done", "secret:authorize:~/.ssh/locked:lockbox", "--manifest", locked)
	if byTool, _ := plan(t, locked); byTool["secret"].State != "done" {
		t.Errorf("passphrase key after done: %+v", byTool["secret"])
	}

	for _, bad := range []string{`{"logins":[{"tool":"aws"}],"keys":[]}`, `{"logins":[{"tool":"gh","host":"github.com"}],"keys":[]}`,
		`{"logins":[],"keys":[{"path":"relative/id","hosts":[]}]}`, `{"logins":[],"keys":[{"path":"~/id","hosts":[{"host":"a b"}]}]}`,
		`{"logins":[{"tool":"codex"},{"tool":"codex"}],"keys":[]}`, `{"logins":[],"keys":[{"path":"~/id","hosts":[{"host":"a"},{"host":"a"}]}]}`,
		`{"logins":[],"keys":[{"path":"~/id","hosts":[]},{"path":"~/id","hosts":[]}]}`,
		`{"logins":[],"keys":[{"path":"~/id","hosts":[{"host":"a","port":"22 x"}]}]}`,
		`{"logins":[{"tool":"gh","host":"github.com","account":"me;rm"}],"keys":[]}`, `{"logins":[],"keys":[{"path":"~/id$(x)","hosts":[]}]}`,
		"{\"logins\":[],\"keys\":[{\"path\":\"~/id\",\"hosts\":[{\"host\":\"a`x`\"}]}]}",
		`{"logins":[],"keys":[{"path":"~/id","hosts":[{"host":"a","user":"me\nx"}]}]}`, `{"logins":[],"keys":[{"path":"~/my id","hosts":[]}]}`} {
		if got, text := botRun(t, 1, bad, "secret", "apply"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("bad section %s: %s", bad, text)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if byTool, _ := plan(t, manifest); fmt.Sprint(byTool["secret"].BlockedBy) != "[need]" {
		t.Errorf("without gh: %+v", byTool["secret"])
	}
	if got, text := botRun(t, 4, section, "secret", "apply"); got["status"] != "blocked" || fmt.Sprint(got["blocked_by"]) != "[need]" {
		t.Errorf("direct apply without gh: %s", text)
	}
}
