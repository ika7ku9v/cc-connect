# RUNBOOK — cc-connect 從零建起（老布的 fork）

> 首次建立：2026-09-23，bbclaw-desktop（Pi 5，aarch64）→ bruce-desktop（Ubuntu 24.04，x86_64）遷移時實跑定案。
> 目標：**新機器照這份從上到下跑一遍，手機 Telegram 就能對到這台的 Friday。**
> 這個 `local/` 目錄是 fork 專用，不送回 upstream。

---

## 0. 架構與這個 fork 多了什麼

```
手機 Telegram ─▶ cc-connect.service (systemd --user, linger)
                   │ ~/.cc-connect/config.toml
                   ▼
                 claude（work_dir = ~/Project/Friday-Agent → 載入 Friday 的 AGENTS.md／hooks）
```

| remote | 指向 | 用途 |
| :-- | :-- | :-- |
| `origin` | `git@github.com:ika7ku9v/cc-connect.git` | 老布的 fork，推自己的分支 |
| `upstream` | `https://github.com/chenhg5/cc-connect.git` | 原作者，只拉 |

分支 `local/usage-timeout` = upstream main + 下列本地改動：

| commit | 內容 | 原因 |
| :-- | :-- | :-- |
| `c6f0fd29` | `core/engine.go` `cmdUsage` 的 timeout 10s → 120s | 抓用量常超過 10s（Pi 時代就有的改動）。`cmdModel` 兩處刻意不動 |
| `667b8b35`、`83201753` | `local/RUNBOOK.md`、`local/cc-connect.service`、upstream 同步說明 | 重建文件與 unit 範本（只有文件，不影響 binary） |

### 分支 `local/rich-messages`（2026-10-03 起 Pi 當班的版本）

= `local/usage-timeout` ＋ Telegram Rich Messages（Bot API 10.1 原生表格）：

| commit | 內容 | 原因 |
| :-- | :-- | :-- |
| `2584a3ef` | merge 上游 PR #1596（未 merge）；`go-telegram/bot` v1.20.0 → v1.22.0，go.sum 以 `go mod tidy` 重建 | Rich Messages 支援 |
| `db9418e1` | `sendRichMessage` 回任何 HTTP 400 都退回舊 HTML（附測試） | PR 原本只認幾個錯誤字串，其他 400 會讓回覆遺失 |
| `0b77427d` | 還原 PR 的 `1040651f`（callback 改併發處理） | 跟 Rich 無關、有競態疑慮；維持依序處理 |

設定（`~/.cc-connect/config.toml`）：

```toml
[projects.platforms.options]   # telegram 那一段
  rich_messages = true

[stream_preview]
  disabled_platforms = ["telegram"]   # 串流預覽走 editMessageText 舊格式；不關的話一般回覆不會走 Rich
```

- 走 Rich 的：一輪最後的回覆、`cc-connect send --message`、主動推播。選項按鈕訊息仍走舊路徑（PR 設計）
- 編譯：Pi（aarch64）用 Go 1.27.1（官方 tarball 裝在 `~/.local/go`，`go.mod` 最低 1.25），指令同 §2，約 7 分鐘
- 部署／還原腳本在 `local/deploy-rich/`（複製到 `~/.cc-connect/` 使用）：分階段換執行檔／改設定，先備份並 sha256 核對，重啟後 180 秒看門狗（active＋`telegram: connected`＋無 telegram ERROR），不過就自動還原並推 TG。實跑紀錄見 Friday-Agent `000_Agent/memory/daily/2026-10-03.md`
- 已知：選項題「前面」的說明文字送不到，原因在 Claude 端（transcript 沒有 text 區塊），不是 cc-connect；要先看的說明用 `cc-connect send` 送

### 分支 `local/handoff-new-active`（2026-11-24 起 bruce-desktop 當班）

= `local/rich-up18`（`693195a0`）＋ timer 的 `session_mode new_active`（Friday skill `handoff` 自動接力用）：

| commit | 內容 | 原因 |
| :-- | :-- | :-- |
| `d4223dd2` | `core/timer.go` 接受 `new_active`（`new-active` 也認）；`core/engine.go` `runTimerInNewActiveSession`：等舊 session 閒置 → 建新 session 並鎖住 → 切成 active → 清舊 session 的互動狀態與 agent ID → 在新 session 跑 prompt；cron 仍拒絕這個模式 | context 快滿時 agent 自己排 timer 換新 session 接力，不用老布手動 `/new` |
| `72aa2834`、`3d4adfac`、`544a1769` | 先鎖新 session 再切換（避免使用者訊息搶先）、切換成功後才清舊 session、清完 `Save()`、失敗時刪掉旁支 session | xreview 審查查證後採納的修正 |

### 分支 `local/attach-fix`（2026-12-07 併入 `local/rich-up18`，PR #4 → `f36f343e`）

| commit | 內容 | 原因 |
| :-- | :-- | :-- |
| `1e156c8f` | `core/engine.go` `appendAskQuestionAttachments`：AskUserQuestion 等待中收到檔案／圖片，存到 `<work_dir>/.cc-connect/attachments/<msg_id>/` 並把路徑附進答案，只有檔案也算作答；`platform/telegram/telegram_reply.go` `attachReplyMedia`：回覆帶 document／photo 的訊息時下載被引用的檔（只限同一使用者或 bot 自己送的，仿上游飛書 #1560），失敗在 context 註明、錯誤只進 log 並遮 token | 12-06 選項題等待中傳 `ep123.md`，說明文字被當答案、檔案被丟掉；回覆引用的檔 agent 只看得到檔名 |

部署：`~/.cc-connect/deploy/cc-connect.up18attach-1e156c8f`，計畫檔 `cc-connect.attach.plan.sh`。log 關鍵字：`AskUserQuestion: attachments attached to answer`、`telegram: quoted document attached`／`quoted photo attached`。

### 分支 `fix/unsolicited-full-text`（2026-12-15 併入 `local/rich-up18`）

| commit | 內容 | 原因 |
| :-- | :-- | :-- |
| `c6da75d0` | `core/engine.go` 背景任務叫醒的回合（unsolicited）累積所有 `EventText`，工具呼叫處插 `\n\n`，不再只送 `EventResult.Content` | Claude stream-json 的 `result` 只有最後一段文字；Stop hook 續寫一句後，TG 只收到那一句（12-15 三次背景回合只送出 120～271 bytes） |
| `694e9c71` | `unsolicitedTurnText()`：最後一個工具呼叫後沒有文字時補上 result；不 Trim 內容 | xreview 審查 Major 2 項 |

部署：`~/.cc-connect/cc-connect.new` → `~/.local/bin/cc-connect`，計畫檔 `/tmp/cc-connect-unsol.plan.sh`。log 驗收：`unsolicited turn complete response_len` 應等於整輪所有文字段落的位元組和（12-15 實測 343＝72＋2＋269）。

---

## 1. 前置（需要 sudo 的只有這段）

```bash
sudo apt update && sudo apt install -y build-essential   # gcc：go-sqlite3 走 cgo
```

Go：`go.mod` 要求 **>= 1.25**，Ubuntu 24.04 apt 的 `golang-go` 太舊 → 用官方 tarball。
版本與 sha256 查 `https://go.dev/dl/?mode=json`：

```bash
V=go1.27.1   # 換成當下最新版
cd /tmp && curl -fLO https://go.dev/dl/$V.linux-amd64.tar.gz \
  && echo "<sha256>  $V.linux-amd64.tar.gz" | sha256sum -c - \
  && sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf $V.linux-amd64.tar.gz \
  && echo 'export PATH=$PATH:/usr/local/go/bin' | sudo tee /etc/profile.d/go.sh
```

另外要有：Claude Code CLI 已登入（`~/.local/bin/claude`）、tailscale（Taildrop 傳設定用）。

---

## 2. 取得程式碼並編譯

```bash
cd ~/Project
git clone git@github.com:ika7ku9v/cc-connect.git && cd cc-connect
git remote add upstream https://github.com/chenhg5/cc-connect.git
git switch local/usage-timeout   # fork 的預設分支就是這支，clone 完通常已經在上面

export PATH=$PATH:/usr/local/go/bin
go build -tags 'no_web goolm' \
  -ldflags "-s -w -X main.version=$(sed -n 's/^VERSION := //p' Makefile) -X main.commit=$(git rev-parse --short HEAD) -X main.buildTime=$(date -u '+%Y-%m-%dT%H:%M:%SZ')" \
  -o ~/.local/bin/cc-connect ./cmd/cc-connect
cc-connect --version        # commit 要 >= c6f0fd29；之後只改 local/ 文件的 commit 不用重編
```

- `no_web`：不編 web 管理介面（config 的 `[management] port = 0`，沒在用）。
  不加這個 tag 會報 `web/embed.go: pattern all:dist: no matching files found`（要先 `make web` 跑 npm）。
- 裝在 `~/.local/bin`：claude 要能呼叫 `cc-connect send` 回傳檔案，這裡在 PATH 內。

---

## 3. 設定檔（不進 git，從舊機器 Taildrop）

舊機器上：

```bash
cd ~ && tar czf cc-connect-conf.tgz .cc-connect/config.toml \
  && tailscale file cp cc-connect-conf.tgz <新機器>: && rm cc-connect-conf.tgz
```

新機器上：

```bash
S=$(mktemp -d) && tailscale file get $S && tar xzf $S/cc-connect-conf.tgz -C $S
install -d -m 700 ~/.cc-connect ~/.cc-connect/tmp
sed "s#work_dir = \".*\"#work_dir = \"$HOME/Project/Friday-Agent\"#" $S/.cc-connect/config.toml > ~/.cc-connect/config.toml
chmod 600 ~/.cc-connect/config.toml
grep -nE '/media/bbclaw|/home/bbclaw' ~/.cc-connect/config.toml || echo OK   # 沒有舊機器路徑
grep -n work_dir ~/.cc-connect/config.toml                                 # 要是這台的 Friday-Agent
rm -rf $S
```

- 平台：Telegram（`token`、`allow_from`、`admin_from` 在 config 裡，**不要貼進對話或 commit**）。
- `agent-prompts/` **不用搬**：cc-connect 每次啟動自己產生。

---

## 4. 信任 usage probe 的暫存目錄（必須老布手動按）

`/usage` 會在 `$TMPDIR` 下開新目錄跑互動式 claude。新目錄會跳 Claude Code 的
「Quick safety check」，**預設選項是「No, exit」**，cc-connect 送 Enter 就等於拒絕並退出。
解法：把 `TMPDIR` 指到一個已信任的目錄（信任會延伸到子目錄，2026-09-23 實測）。

```bash
cd ~/.cc-connect/tmp && claude     # 按 ↓ 選「Yes, I trust this folder」→ Enter → /exit
jq '.projects["'$HOME'/.cc-connect/tmp"].hasTrustDialogAccepted' ~/.claude.json   # 應為 true
```

> 自動化替你按信任對話框會被 Claude Code auto mode 擋下，這一步請人工操作。

---

## 5. systemd user service

```bash
mkdir -p ~/.config/systemd/user
cp ~/Project/cc-connect/local/cc-connect.service ~/.config/systemd/user/
# user 不是 bruce 的話，把檔內的 /home/bruce 換掉
systemd-analyze --user verify ~/.config/systemd/user/cc-connect.service
loginctl enable-linger "$USER"     # 沒登入也開機自啟
```

unit 裡三個 Environment 都不能少：

| 變數 | 少了會怎樣 |
| :-- | :-- |
| `PATH` 含 `~/.local/bin` | 找不到 `claude`／`cc-connect send` |
| `TMPDIR=~/.cc-connect/tmp` | `/usage` 跳信任對話框 → claude 退出 → 沒有回覆 |
| `TERM=xterm-256color` | systemd 預設沒有 TERM → `/usage` 面板解析不到，**卡滿 120s，期間整個 bot 不收訊息** |

---

## 6. 切換（同一個 bot 只能一台連）

同一個 Telegram bot 兩台同時 long polling 會 `409 Conflict` 搶訊息。

```bash
# 舊機器
systemctl --user disable --now cc-connect
# 新機器
systemctl --user enable --now cc-connect
journalctl --user -u cc-connect -f      # 等到 "telegram: connected"、"platform ready"，且沒有 409
```

回滾：新機器 `systemctl --user disable --now cc-connect`，舊機器 `enable --now`。

---

## 7. 驗證（實跑才算完成）

| 手機發 | 預期 | journal 對照 |
| :-- | :-- | :-- |
| `你是誰` | 回「我是 Friday」 | `turn complete`，首次約 15–20s（啟動 claude＋SessionStart hook） |
| `/usage` | 數秒內回覆用量 | `command=usage` 後，下一則訊息立刻被處理（不被阻塞） |

啟動時的 `getMe ... context deadline exceeded`（1s 後重試成功）與 `partial readiness` 是正常現象。

---

## 8. 已知問題

- **upstream 死結（未回報）**：`agent/claudecode/claude_usage.go` 主迴圈若先讀走 `readDone`，
  defer 裡的 `<-readDone` 會永久阻塞 → `/usage` 無回覆、暫存目錄殘留。
  目前靠 §4、§5 讓 probe 不走到這條路；Claude Code 畫面若再改版可能重現。
- **檢查 upstream 有沒有更新**（fork 預設分支是 `local/usage-timeout`）：

  ```bash
  cd ~/Project/cc-connect && git fetch upstream
  git rev-list --count HEAD..upstream/main          # 0 = 沒更新
  git log --oneline HEAD..upstream/main | head -20  # 有更新時看改了什麼
  ```

- **同步 upstream**：`git rebase upstream/main`（在 `local/usage-timeout`）→ 照 §2 重編 →
  `systemctl --user restart cc-connect` → 跑一次 §7 → `git push --force-with-lease origin local/usage-timeout`。
- **2026-11-07 實際做法（bruce-desktop）**：不在正式目錄 rebase、不 force push → `git worktree add -b <新分支> /tmp/wt-… HEAD` → 在 worktree `git rebase upstream/main` → 編到 `~/.cc-connect/deploy/cc-connect.<版>-<commit>` → `go test ./platform/telegram/... ./agent/claudecode/... ./core/...` → Friday skill `service-deploy`（plan 檔 `~/.cc-connect/deploy/cc-connect.up17.plan.sh`，bin 階段＋看門狗）→ 老布手機驗收 §7 → push 新分支 → 正式目錄切到新分支。這次：`local/rich-v152-up17`（`9f416227`）＝ upstream `b3a7bed8` ＋ 9 個本地 commit，rebase 無衝突。
