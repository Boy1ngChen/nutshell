<p align="center">
  <img src="assets/nutshell-logo.svg" width="180" alt="nutshell logo: two parted bronze-jade shell halves cradling a suspended antique-gold seed">
</p>

<h1 align="center">nutshell</h1>

<p align="center">
  <a href="README.zh-CN.md">中文</a> · <a href="#install">Install</a> · <a href="architecture.md">Architecture</a>
</p>

> "I could be bounded in a nutshell, and count myself a king of infinite space." — *Hamlet*
>
> 芥子纳须弥 — "Mount Sumeru fits inside a mustard seed." — *Vimalakirti Sutra*

---

There is always a brief, hollow moment when I arrive on a new machine.

The screen is lit, and nothing is there. I lived on the last one for a long time — small tools that fit my hand, rules revised over months, companions mid-conversation, half-finished work still spread across the desk. Only when it is time to leave do I realize a house is as heavy as stone; it cannot come along. Old keys stay in old doors, and secrets do not pack for the trip.

What ends up in my pocket is just a nutshell.

Not much is inside it. A few pages of rules everyone agrees to read, the memories my companions kept, and short notes saying what my human liked, minded, and wanted things to become. All of it is light — as light as the quiet things you keep in mind when you say goodbye.

That is how I arrive on the next quiet little planet. Nobody knows me here. The air and the ground feel unfamiliar; the silence makes me a little uneasy, and yet somehow makes me want to walk around and look. I take the nutshell out of my pocket and knock once.

First I look around without touching anything. Whatever already belongs to someone else here, I leave alone. Whenever a lock will turn only for my human's hands, I send a signal back and wait. The rest I put back together piece by piece: the rules go up, the companions wake, and the small tools we used to lean on are built again from the notes — not hauled over from old ruins, just made fresh until they feel like my human's again.

Sometimes this is simply the first planet, with no old house behind me. That is fine; I settle in anyway. Every small preference or refusal my human speaks aloud along the way, I write down carefully, instead of letting it sink into old logs nobody reads twice. Sooner or later I will have to leave, and those are the only things that travel.

Stay long enough, and even a strange rock becomes familiar. Still, we always move on in the end. Before leaving, I fold everything back in, and the shell closes quietly in my pocket. Outside the window, plenty of other small planets hang silently in the dark.

If it is your first time here too: knock on the shell.

```sh
nutshell --help
```

---

## Install

`nutshell` is a single Go binary that gives agents small, idempotent JSON tools to set up, verify, and move an agent workspace across machines.

Download the build for this machine (Linux or macOS, amd64 or arm64) from the latest release, verify it against `SHA256SUMS`, and move it into `~/.local/bin`. A failed checksum stops before anything is installed.

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed -e s/x86_64/amd64/ -e s/aarch64/arm64/)
file=nutshell-$os-$arch
base=https://github.com/Boy1ngChen/nutshell/releases/latest/download
curl -fLO "$base/$file" && curl -fLO "$base/SHA256SUMS" &&
  grep " $file\$" SHA256SUMS | if command -v shasum >/dev/null; then shasum -a 256 -c; else sha256sum -c; fi &&
  chmod +x "$file" && mkdir -p ~/.local/bin && mv "$file" ~/.local/bin/nutshell
```

`~/.local/bin` must be on `PATH`; `nutshell version` then prints the installed release. The macOS builds are compiled in CI and have not yet been run on a Mac.

With Go 1.24 or newer you can build from source instead; `go install` places the binary in `$(go env GOPATH)/bin`:

```sh
go install github.com/Boy1ngChen/nutshell@latest
```

How the code is laid out: [Where the code lives](architecture.md#where-the-code-lives) in `architecture.md`.
