# QuietSeal

把私密内容投给云端 agent。每个平台只有一个可执行文件，`user` 和 `agent` 是它的两个子命令。用户端保存已核对的公钥，agent 私钥只在云端生成、保存和使用。CLI 使用英文 ASCII；文件和 stdin 逐字节传递，支持中文、换行、NUL 与其他二进制数据。

## 一键安装、更新、卸载

已经登录 GitHub CLI 且可访问本私库时：

```sh
gh release download -R PeterFujiyu/quietseal -p install-quietseal.sh && bash install-quietseal.sh
```

安装器自动拉取最新正式 Release、选择架构并核对 SHA-256。它将程序、公开邀请和管理器放在 `~/.local/bin/quietseal/`；开启新终端后可用 `quietseal`。若 `~/.local/bin` 已在 PATH 上，那里还会提供 `qs` 快捷方式；同名 `quietseal` 已是安装目录，无法在同级再放同名软链接。管理器也有独立软链接。现有同名快捷方式会保留。

```sh
quietseal-manager update
quietseal-manager uninstall
quietseal-manager uninstall --purge
quietseal-manager uninstall --nopurge
```

终端中直接卸载会询问是否清除所有本机用户配对和收件人配置，默认保留。无交互终端时同样保留。指定 `--purge` 清除、`--nopurge` 保留，两者均跳过询问。卸载会移除托管程序、软链接与安装器写入的 PATH 段；清理范围限定为用户状态文件，agent 私钥与另存的密文、明文继续保留。若用 `QUIETSEAL_HOME` 自定义过状态位置，运行彻底卸载时用同一个变量。`--no-path` 可只安装文件，不修改 shell 启动文件，也不建快捷方式。

安装后首次配对时，请将以下配对示例里的 `./quietseal` 换成 `quietseal`，将 `--invite agent.invite` 换成 `--invite "$HOME/.local/bin/quietseal/agent.invite"`。

从 v0.1.x 升级时，请在新目录重新下载一次新版安装器并运行。旧管理器只认识旧版压缩包；新版安装器会识别已有安装标记、保留配对、更新原路径上的程序和管理器。之后使用 `quietseal-manager update` 即可。

## 选择或迁移多个接收 agent

以下示例用 `work` 作为第二个 agent 的本地别名。用它自己的公开邀请和经过核对的完整指纹开始配对：

```sh
quietseal user pair-start --agent work --invite work.invite --fingerprint FULL_VERIFIED_64_HEX
# 把请求交给 work 的 agent，再把该 agent 的回执保存为 work.receipt
quietseal user pair-finish --agent work --in work.receipt
quietseal user list
quietseal user seal --agent work --file message.bin --out work.age
quietseal user select --agent work
quietseal user select --clear
```

明确传入的 `--agent` 优先。设置默认项后可以省略别名。仅有一个目标时自动选择它；有多个目标且无默认时，交互终端显示菜单，管道要求指定别名。初次单目标配对默认使用别名 `default`。旧版的已验证或待确认状态会保留在该别名下，现有云端 agent 身份和公开邀请继续有效。配置写入升级后的格式后，请使用新版客户端操作。

```sh
quietseal user export --out agents.json
quietseal user import --in agents.json
quietseal user list
quietseal user pair-start --agent work --fingerprint FULL_VERIFIED_64_HEX
```

本地所有别名、配对与默认项集中在一个受限的 `user/pair.json`。用于跨设备交换的 `agents.json` 为版本 1 的公开配置，含 `version`、可选 `default`、`agents` 数组，每项只有 `alias`、`invite`、`fingerprint`。导入同名同公钥保留已有验证，新增项要在新机器上逐一核对指纹并配对。新配置可采用导入文件的默认值，已有配置保留当前默认值。同一文件内重复别名、同名换钥、指纹错误或格式错误都会使整次导入失败。别名最多 48 个 ASCII 字符，以字母或数字开头，可含点、横线和下划线，最多 128 个 agent。

## 选择可执行文件（手动安装）

下载适合平台的文件。Apple 芯片选 `quietseal-darwin-arm64`，Intel Mac 选 `quietseal-darwin-amd64`，x86-64 Linux 云电脑选 `quietseal-linux-amd64`。各平台二进制、安装器、校验清单、第三方许可证和公开邀请都是独立 Release 资产。下载全部资产后，可在同一目录运行 `shasum -a 256 -c SHA256SUMS`。对照可信发布渠道给出的 SHA-256 后，把对应文件命名为 `quietseal` 并赋予执行权限。以下示例用 `./quietseal` 调用。整个构建和测试在云端完成。

## 首次配对，只需一轮聊天

**随安装交付邀请。** agent 在云端的私有工作目录运行以下命令。它把公开邀请写到 stdout，把完整 SHA-256 指纹写到 stderr。以后用 `agent public` 可重新导出相同邀请。私钥保存在云端状态目录中。

```sh
umask 077
./quietseal agent init > agent.invite
```

agent 随安装包提供公开邀请。用户通过已验证的独立渠道（例如已知号码的语音通话）核对完整的 64 位十六进制指纹。若安装包和指纹都来自同一可篡改来源，攻击者可将两者一起替换。可用 `./quietseal token show --in agent.invite` 查看邀请内容对应的指纹。

**用户发一条请求。** 保存收到的邀请为 `agent.invite`。在本机执行下列命令，将占位符换成已核对的完整指纹，再把输出的单行请求通过已认证的聊天发给 agent。配对只传一次性随机数。

```sh
./quietseal user pair-start --invite agent.invite --fingerprint 'FULL_VERIFIED_64_HEX_FINGERPRINT'
```

**agent 回一条回执。** 在云端运行以下命令，粘贴请求，换行并按 Ctrl-D 结束输入。将 stdout 的单行回执发回同一聊天。

```sh
./quietseal agent respond
```

**用户在本机完成。** 执行以下命令，粘贴回执，换行并按 Ctrl-D。出现 `Paired. Agent public key pinned.` 即可投递，无需再发消息。用户端会拒绝未配对加密、错误回执以及替换已固定的公钥。

```sh
./quietseal user pair-finish
```

邀请也可以用 `--invite -` 从 stdin 输入。请求和回执可通过 `--in FILE` 读取，`pair-start` 与 `respond` 支持 `--out NEW_FILE`。没有剪贴板时，`./quietseal token show --in FILE` 在 stdout 每八个字符分组，stderr 显示抄写校验值，邀请还显示完整指纹和短指纹。接收端只忽略 ASCII 空白。大小写和 `-` 都须保留。短指纹和校验值供人工定位错误，配对仍须核对完整指纹、验证完整回执。

挑战有效期为十分钟，双方应保持系统时钟同步。确认值或请求丢失、输出投递失败或超时，可在过期后重新运行 `pair-start`。agent 会在返回回执前持久化已用随机数的摘要，用户也只接受当前挑战一次。选用新输出文件名；CLI 拒绝覆盖已有文件，shell 自身的 `>` 重定向仍能截断文件。

## 日常投递

在交互终端直接运行 `quietseal` 即可开始编辑。至少需要一个已完成配对的 agent。保存后，只有一个已验证收件人时直接使用它；有多个时使用已验证的默认收件人，若无可用默认项，才显示选择菜单。在菜单输入 `q` 或直接回车可取消。仅导入或尚待确认的收件人不会出现在菜单中。密文输出到 stdout，可直接复制或重定向。

标准输入不是终端时，裸命令沿用显示帮助的行为。管道投递请显式使用 `quietseal user seal --stdin`。

默认查找顺序是 nvim、vim、vi。在编辑器里写正文并用 `:wq` 保存退出，`:cq` 取消；未保存的空缓冲区也会取消。将输出的完整 age 装甲文本（含起止行）复制到已认证的聊天。也可以明确选择输入和输出。

```sh
./quietseal user seal
./quietseal user seal --file message.bin --out message.age
./quietseal user seal --stdin --out message.age < message.bin
```

直接将上游程序的输出通过管道传给 `user seal --stdin`，QuietSeal 不会为该输入创建明文临时文件。避免把真实秘密作为命令参数或 shell 字面量。正文最多 1 MiB，stdin 和文件支持空内容。编辑器按其文本保存规则处理编码和末尾换行；需要逐字节保留时使用文件或 stdin。

agent 在云端从认证聊天收取密文，在受限目录运行：

```sh
./quietseal agent open --in message.age --out received.bin
```

鉴别并完整读到密文末尾后才发布模式 0600 的新文件。成功解密不向 stdout/stderr 写出正文。后续处理应直接读取该文件，将明文、衍生内容、备份和日志作为敏感数据管理；避免用 `cat`、调试输出或执行记录回显秘密。普通消息未做发送者签名，任何持有公钥者都可生成密文，来源依靠已认证聊天。普通消息可以被重放；一次性消费仅用于配对。

## 存储与边界

- `QUIETSEAL_HOME` 可指定可信父目录下的绝对路径。默认使用系统用户配置目录中的 `quietseal`。角色目录分别为 `agent/` 与 `user/`。目录限制到 0700，私钥、配对与重放状态写为 0600。使用本地文件系统，需支持文件锁、硬链接和原子重命名。云端私钥没有额外的磁盘口令，保护依赖主机和文件访问控制；切勿把状态目录加入源码仓库。
- 采用锁定的 Go 模块 `filippo.io/age v1.4.0` 及标准混合收件密钥（X25519 + ML-KEM-768）。正文为标准 age 装甲，受认证的明文内包含版本化用途标签。配对请求携带标准 age 二进制密文，内含独立用途标签、目标指纹、32 字节随机数和到期时间。公钥指纹是规范 age 公钥字符串（无换行）的 SHA-256。
- 三种配对令牌均为无填充 Base64URL。解码后为 ASCII `QS`、版本字节 1、类型 I/Q/R、载荷及前述字节 SHA-256 的前 4 字节。三类载荷依次为公钥、加密挑战、解密得到的完整随机数。外层的公开抄写校验不提供身份认证。挑战与正文的内层用途标签也会验证，不能通过替换外层类型混用。用户匹配确认值后清除待验证状态，仅保留固定收件公钥和已配对标记。
- 轮换时在新的私有 `QUIETSEAL_HOME` 初始化新身份，在用户端新的状态目录重新核对指纹并配对。新投递使用新公钥。静态收件密钥不提供前向保密：若旧私钥泄露，已保存的旧密文仍可解密。丢失旧私钥会失去解密旧密文的能力。
- 编辑器在独立的 0700 临时目录中操作 0600 文件，隔离 HOME、XDG 和 TMPDIR，禁用配置、modeline、交换、备份、持久撤销以及 Viminfo/ShaDa。vi 后备要求 Vim 兼容实现；不兼容时明确报错并提示 stdin。信任 PATH 中的编辑器。正常退出、取消和受理的中断会清理临时目录。SIGKILL、断电、文件系统快照、交换分区、终端录制或恶意程序仍可能留存明文；删除临时文件不能保证物理擦除。

## 从源码复现

使用 Go 1.27.4。已提交 `go.mod` 与 `go.sum`，构建使用 `CGO_ENABLED=0`。在项目根目录执行：

```sh
go mod download
go mod verify
go test -mod=readonly -count=1 -v ./...
go vet -mod=readonly ./...
sh build.sh
(cd dist && shasum -a 256 -c SHA256SUMS)
sh smoke.sh ./dist/quietseal-linux-amd64
python3 editor_smoke.py ./dist/quietseal-linux-amd64
sh integration.sh
```

测试与 smoke 使用临时合成身份。集成测试从 Git 历史中的固定 v0.1.0 提交编译旧客户端与 agent，需完整仓库历史。回归脚本在 Linux amd64 云电脑实际运行；PTY 验收需要 Python 3、控制终端支持和已安装的兼容编辑器。此次测试使用了 vi（Vim tiny 9.1），覆盖保存、取消、保存后向 CLI 发送 SIGTERM。在隔离的临时目录、HOME 和 XDG 目录检查编辑器痕迹与合成明文标记。macOS arm64、amd64 在云端交叉编译，并检查 Mach-O 架构，未在 Mac 上执行。构建输出及 SHA-256 位于 `dist/`。

GitHub Actions 在常规 push 与 PR 运行测试并交叉编译三个目标；版本标签（如 `v0.2.0`）通过测试后发布独立资产。

[age Go API](https://pkg.go.dev/filippo.io/age@v1.4.0) · [age 格式规范](https://age-encryption.org/v1)
