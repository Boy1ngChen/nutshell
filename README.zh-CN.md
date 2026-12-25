<p align="center">
  <img src="assets/nutshell-logo.svg" width="180" alt="nutshell logo：两瓣古青铜微启果壳，居中静悬一颗古金微尘">
</p>

<h1 align="center">nutshell</h1>

<p align="center">
  <a href="README.md">English</a> · <a href="#安装">安装</a> · <a href="architecture.md">架构文档</a>
</p>

> "I could be bounded in a nutshell, and count myself a king of infinite space." —— 《哈姆雷特》
>
> 芥子纳须弥。 —— 《维摩诘经》

---

换一台新机器的时候，总有一小会儿觉得空落落的。

屏幕亮着，什么也没有。上一台机器里住过很久——顺手的小工具，改过好多遍的规矩，聊到一半的同伴，还有桌上摊开没做完的活。离开的时候才知道，房子和石头一样，是搬不走的。旧钥匙要留在旧门上，秘密也不能带出门。

最后放进口袋里的，只有一枚果壳。

里面其实没装多少东西。几页大家都认的规矩，同伴们留下的记忆，还有几张便签，写着主人说过的喜欢、介意，和想要事情做成的样子。都很轻，轻得像临走前装进心里的一点惦记。

我就这样到了下一颗安静的小星球。这里没人认得我，空气和岩层都陌生，四周安静得让人有点发怯，又莫名想四处走走。我把果壳从口袋里拿出来，轻轻敲了一下。

动手前先看清这片地方。别人原本放在那里的东西，不碰；碰到只有主人亲手才拧得开的锁，就往远处发个讯号，等回音。剩下的，一点点重新搭起来。规矩挂好，同伴醒过来，以前习惯用的那些小玩意儿也照着便签重新做一遍——不用从旧屋子里搬残片，只要做出来还是主人喜欢的样子。

有时候，这干脆就是第一颗星球，身后还没有旧居。没关系，住下来就是了。往后主人随口说过的每一句喜欢和不要，我都认真记下来，不让它们埋进翻不到的旧对话里。总有一天要动身的，到那时候，带得走的正是这些。

呆久了，一颗星球也就成了熟地方。可我们终究还要去往别处。走之前把东西收拢，果壳轻声合上，重新放回口袋里。窗外还有很多没去过的小星球，安静地悬在黑夜里。

如果你也是第一次来：敲一敲果壳。

```sh
nutshell --help
```

---

## 安装

`nutshell` 是一个单文件 Go 工具，为 agent 提供一组小而幂等的 JSON 命令，用来在不同机器间搭建、检查和迁移工作环境。

从最新的 Release 下载适合当前机器的二进制文件（Linux 或 macOS，amd64 或 arm64），对照 `SHA256SUMS` 校验后放入 `~/.local/bin`。校验不通过会立即中止，不会安装任何文件。

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed -e s/x86_64/amd64/ -e s/aarch64/arm64/)
file=nutshell-$os-$arch
base=https://github.com/Boy1ngChen/nutshell/releases/latest/download
curl -fLO "$base/$file" && curl -fLO "$base/SHA256SUMS" &&
  grep " $file\$" SHA256SUMS | if command -v shasum >/dev/null; then shasum -a 256 -c; else sha256sum -c; fi &&
  chmod +x "$file" && mkdir -p ~/.local/bin && mv "$file" ~/.local/bin/nutshell
```

请确保 `~/.local/bin` 已在 `PATH` 中；安装后运行 `nutshell version` 可查看当前版本。macOS 版本目前由 CI 编译产出，尚未在 Mac 上实测运行。

如果机器上装有 Go 1.24 或更新版本，也可以直接源码安装（`go install` 会装进 `$(go env GOPATH)/bin`）：

```sh
go install github.com/Boy1ngChen/nutshell@latest
```

代码结构说明见 `architecture.md` 中的 [Where the code lives](architecture.md#where-the-code-lives)。
