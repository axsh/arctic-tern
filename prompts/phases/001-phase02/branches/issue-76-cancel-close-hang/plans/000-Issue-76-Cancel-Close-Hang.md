# 000-Issue-76-Cancel-Close-Hang

> **Source Specification**: [000-Issue-76-Cancel-Close-Hang.md](../ideas/000-Issue-76-Cancel-Close-Hang.md)
>
> **Related Issue**: [#76](https://github.com/axsh/arctic-tern/issues/76)

## Goal Description

Issue #76 の Tern 側根治 T1–T5 を実装する。Claude Code / Codex の `ProcessManager` が `cmd.Wait()` を一度だけ所有し、`Stop` / `Close` / drain timeout / cancel / terminate が上限時間内に戻るようにする。Close が遅れても実行登録を外し、turn gate を解放し、cancel 後に同一 session を再利用できるようにする。cardbot の R1–R7 は kanban-demo 側の要件であり、本計画では実装しない。

## User Review Required

None.

## Requirement Traceability

| Requirement (from Spec) | Implementation Point (Section/File) |
| :--- | :--- |
| T1 drain timeout は Close 未完了でも登録解除。`followable=false`。Warn 本文と `client drain timeout` 維持。後継 execution は無視 | Proposed Changes > `handler_retry.go` `stopExecOnDrainTimeout`。テスト `TestStopExecOnDrainTimeout_UnregistersWhenCloseBlocks` |
| T2 cancel / terminate は Close 未完了でも既定 10 秒以内に応答。cancel は非 closed、terminate は closed | Proposed Changes > `handler.go` / `turn_stop.go` / `WithSessionCloseTimeout`。テスト `TestHandleCancel_ReturnsWhenCloseBlocks` / `TestHandleTerminate_ReturnsWhenCloseBlocks` |
| T3 Wait 一本化。stdout は自分で `cmd.Wait()` しない。回収済み・already waited は Stop が戻る。猶予後 wait にも上限。Stop 冪等 | Proposed Changes > Claude/Codex `process.go`。テスト `TestProcessManager_StopAfterProcessExit` / `TestProcessManager_ConcurrentStop` / 既存 `TestProcessManager_StopIdempotent` |
| T4 error + 残留登録を cancel/terminate で回復。PATCH と次メッセージが永久 busy にならない。既存 cancel 契約維持 | Proposed Changes > cancel/terminate 登録解除。テスト `TestHandleCancel_RecoversBusyAfterBlockedClose` と既存 `TestHandleCancel_DoesNotStartReplanTurnAndNextTurnCompletes` |
| T5 Close 上限超過後も turn gate を解放。後続 cancel / PATCH / messages が先行 Close を待たない | Proposed Changes > `handleCancel` / `handleTerminate` / `handlePatchSession`。テスト `TestHandleCancel_ReleasesTurnGateWhenCloseBlocks` |
| 受け入れ 1–3 Wait / Stop / Close Once | T3 の ProcessManager / session Close テスト |
| 受け入れ 4 drain 後 followable | T1 テスト |
| 受け入れ 5–6 cancel/terminate 応答と次ターン | T2 / T4 テスト |
| 受け入れ 7–8 登録回復と gate | T4 / T5 テスト |
| 受け入れ 9 既存 cancel 契約 | 既存 `handler_cancel_test.go` |
| 受け入れ 10 cardbot R1–R7 | 先送り。仕様どおり本リポジトリの実装対象外 |
| R1–R7 | 先送り。仕様「本リポジトリで実装するのは T1–T5」 |
| O1 一意ログ | Proposed Changes > close timeout / stop wait timeout の Warn |
| O2 live Claude cancel | 任意。CLI が無い環境では単体を正とする。既存 live cancel は回帰として `--specify` する |

## Proposed Changes

計画の記述順は planning-rules に従い、各コンポーネントで `_test.go` を先に置く。

### 1. Claude ProcessManager Wait 所有

#### [MODIFY] [shared/libs/go/codingagent/claudecode/process_wait_internal_test.go](shared/libs/go/codingagent/claudecode/process_wait_internal_test.go)

*   **Description**: T3 のレッドテストを先に追加する。実装前は現行の二重 Wait / unbounded `<-done` で失敗することを確認する。
*   **Technical Design**:

```go
func TestProcessManager_StopAfterProcessExit(t *testing.T) {
    // Start a short-lived process (Windows: cmd /c exit 0, Unix: true).
    // Call Stop after the process has exited.
    // Stop must return within 10s.
}

func TestProcessManager_ConcurrentStop(t *testing.T) {
    // Start sleep/ping. Two goroutines call Stop.
    // Both must return within 10s. Second Stop is idempotent.
}

func TestClaudeSession_ConcurrentClose(t *testing.T) {
    // Two goroutines call claudeSession.Close.
    // Both return within 10s.
}
```

*   **Logic**:
    *   プロセス終了後の Stop、同時 Stop、同時 Close が 10 秒以内に戻ることを断言する。
    *   既存 `TestProcessManager_StopIdempotent` は回帰として残す。

#### [MODIFY] [shared/libs/go/codingagent/claudecode/process.go](shared/libs/go/codingagent/claudecode/process.go)

*   **Description**: `cmd.Wait()` の所有者を ProcessManager に一本化する。stdout ループと `Stop` が同時に `Wait` しない。
*   **Technical Design**:

```go
const (
    gracefulShutdownTimeout = 5 * time.Second
    forceKillWaitTimeout    = 5 * time.Second
)

type ProcessManager struct {
    cmd         *exec.Cmd
    cancel      context.CancelFunc
    logger      logger.Logger
    stderrBuf   *bytes.Buffer
    stdinWriter io.WriteCloser
    stdinMu     sync.Mutex
    stopOnce    sync.Once
    stopErr     error
    waitOnce    sync.Once
    waitDone    chan struct{}
    waitErr     error
}

func (pm *ProcessManager) ensureWait() {
    pm.waitOnce.Do(func() {
        pm.waitDone = make(chan struct{})
        go func() {
            var err error
            if pm.cmd != nil {
                err = pm.cmd.Wait()
            }
            pm.waitErr = err
            close(pm.waitDone)
        }()
    })
}

func (pm *ProcessManager) waitResult(timeout time.Duration) (error, bool) {
    pm.ensureWait()
    if timeout <= 0 {
        <-pm.waitDone
        return normalizeWaitErr(pm.waitErr), true
    }
    select {
    case <-pm.waitDone:
        return normalizeWaitErr(pm.waitErr), true
    case <-time.After(timeout):
        return nil, false
    }
}

func normalizeWaitErr(err error) error {
    if err == nil {
        return nil
    }
    msg := err.Error()
    if strings.Contains(msg, "Wait was already called") ||
        strings.Contains(msg, "no child processes") ||
        strings.Contains(msg, "waitid") {
        return nil
    }
    return err
}
```

*   **Logic**:
    *   `StartProcess` は `cmd.Start()` 成功直後に `pm.ensureWait()` を呼ぶ。
    *   stdout ループ末尾の `cmd.Wait()` を `pm.waitResult(0)` に置き換える。stderr 待ちと stdin 扱いは現行どおり。
    *   `stopOnceBody` は新しい `cmd.Wait()` を起動しない。
    *   Windows: 現行どおり `taskkill` と `cancel` のあと、`waitResult(forceKillWaitTimeout)` で回収完了を待つ。戻らなければ Warn `process stop wait timed out` を出して `nil` を返す。
    *   Unix: SIGTERM 後 `waitResult(gracefulShutdownTimeout)`。戻らなければ `cancel` し、`waitResult(forceKillWaitTimeout)`。それでも戻らなければ Warn `process stop wait timed out` を出して timeout error ではなく停止完了として戻る（呼び出し元 Close を解放するため）。仕様 T3 は「上限後は Stop が戻ること」。
    *   `ProcessState != nil`、プロセス不在、ECHILD、`Wait was already called` は停止完了として扱う。
    *   `waitErr` は `close(waitDone)` の前に書く。受信側は channel close の happens-before で読む。

#### [MODIFY] [shared/libs/go/codingagent/claudecode/adapter.go](shared/libs/go/codingagent/claudecode/adapter.go)

*   **Description**: `claudeSession.Close` は現行の `sync.Once` を維持する。`Stop` が上限内に戻ることで Once が完了し、`closeHook` が走る。
*   **Logic**: Close 自体に別 Wait を足さない。Stop の契約変更で Once 待ちが解けることを `TestClaudeSession_ConcurrentClose` で確認する。

#### [MODIFY] [shared/libs/go/codingagent/claudecode/adapter_lifecycle_internal_test.go](shared/libs/go/codingagent/claudecode/adapter_lifecycle_internal_test.go)

*   **Description**: 既存の冪等 Stop と untrack を回帰として維持する。必要なら短命プロセスでも Stop が戻るケースを足す。

### 2. Codex ProcessManager Wait 所有

#### [MODIFY] [shared/libs/go/codingagent/codex/process_wait_internal_test.go](shared/libs/go/codingagent/codex/process_wait_internal_test.go)

*   **Description**: Claude と同じ T3 テストを Codex に置く。
*   **Logic**: `TestProcessManager_StopAfterProcessExit`、`TestProcessManager_ConcurrentStop`、`TestCodexSession_ConcurrentClose`。

#### [MODIFY] [shared/libs/go/codingagent/codex/process.go](shared/libs/go/codingagent/codex/process.go)

*   **Description**: Claude と同じ Wait 所有・上限・`normalizeWaitErr` を入れる。
*   **Logic**:
    *   stdout ループの `cmd.Wait()` を `pm.waitResult(0)` に置き換える。現行の stdin close は維持する。
    *   `stopOnceBody` の Unix `go func() { done <- pm.cmd.Wait() }()` と unbounded `err = <-done` を削除し、`waitResult` を使う。
    *   `CODEX_HOME` の `RemoveAll` は Stop 本体の最後で現行どおり行う。Wait 上限超過でも掃除は試みる。

#### [MODIFY] [shared/libs/go/codingagent/codex/adapter.go](shared/libs/go/codingagent/codex/adapter.go)

*   **Description**: `codexSession.Close` の Once は維持し、Stop 契約に依存して完了させる。

### 3. agentservice の Close 上限と登録解除

#### [NEW] [shared/libs/go/agentservice/close_timeout_test.go](shared/libs/go/agentservice/close_timeout_test.go)

*   **Description**: Close がブロックする stub session で T1/T2/T4/T5 を HTTP と内部 API で検証する。実装前に失敗させる。
*   **Technical Design**:

```go
type blockingCloseSession struct {
    id     string
    block  chan struct{}
    closed atomic.Bool
}

func (s *blockingCloseSession) Close() error {
    s.closed.Store(true)
    <-s.block
    return nil
}

func TestStopExecOnDrainTimeout_UnregistersWhenCloseBlocks(t *testing.T)
func TestHandleCancel_ReturnsWhenCloseBlocks(t *testing.T)
func TestHandleTerminate_ReturnsWhenCloseBlocks(t *testing.T)
func TestHandleCancel_RecoversBusyAfterBlockedClose(t *testing.T)
func TestHandleCancel_ReleasesTurnGateWhenCloseBlocks(t *testing.T)
```

*   **Logic**:
    *   サーバは `WithSessionCloseTimeout(200 * time.Millisecond)` を使う。
    *   drain timeout: `stopExecOnDrainTimeout` 後に registry が空、GET `followable=false`。Warn `SSE drain timed out; stopping agent process` と content `client drain timeout` は維持。
    *   cancel: HTTP が 2 秒以内に 200、`status=cancelled`、session は非 closed、`followable=false`。
    *   terminate: HTTP が 2 秒以内に 200、status `closed`。
    *   T4: cancel 後に PATCH `config_dir` が 409 busy のまま残らない。次の messages が busy で落ちない。
    *   T5: cancel 中に Close がブロックしていても、cancel 応答後の PATCH が gate 待ちで止まらない。
    *   テスト終了時に `close(block)` して Close goroutine を回収する。

#### [MODIFY] [shared/libs/go/agentservice/service.go](shared/libs/go/agentservice/service.go)

*   **Description**: Close 上限の server option を追加する。
*   **Technical Design**:

```go
const defaultSessionCloseTimeout = 10 * time.Second

func WithSessionCloseTimeout(d time.Duration) ServerOption {
    return func(s *Server) { s.sessionCloseTimeout = d }
}

func (s *Server) closeTimeout() time.Duration {
    if s.sessionCloseTimeout > 0 {
        return s.sessionCloseTimeout
    }
    return defaultSessionCloseTimeout
}
```

*   **Logic**: 本番既定は仕様どおり 10 秒。テストだけ短縮する。

#### [NEW] [shared/libs/go/agentservice/close_timeout.go](shared/libs/go/agentservice/close_timeout.go)

*   **Description**: session Close を上限付きで待つ共通関数。
*   **Technical Design**:

```go
func (s *Server) closeAgentSession(sessionID string, sess codingagent.Session) {
    if sess == nil {
        return
    }
    done := make(chan struct{})
    go func() {
        _ = sess.Close()
        close(done)
    }()
    select {
    case <-done:
    case <-time.After(s.closeTimeout()):
        if s.logger != nil {
            s.logger.Warn("agent session close timed out",
                "session_id", sessionID,
                "timeout", s.closeTimeout().String())
        }
    }
}
```

*   **Logic**: Close の error は現行どおり best-effort。上限超過でも呼び出し元へ戻る。遅れて戻った Close は登録を復活させない。

#### [MODIFY] [shared/libs/go/agentservice/handler_retry.go](shared/libs/go/agentservice/handler_retry.go)

*   **Description**: `stopExecOnDrainTimeout` の `exec.agentSess.Close()` を `closeAgentSession` に置き換える。
*   **Logic**:
    *   後継 execution 判定、`markStopped(stopReasonDrainTimeout)`、Warn `SSE drain timed out; stopping agent process`、reattach timer 停止は現行どおり。
    *   Close 待ちのあと、現行どおり `UnregisterIf` / `UnregisterActiveSession` / `UnregisterExecCancel` する。Close 上限超過でもこの解除を行う。
    *   terminal content `client drain timeout` は維持する。

#### [MODIFY] [shared/libs/go/agentservice/turn_stop.go](shared/libs/go/agentservice/turn_stop.go)

*   **Description**: `stopInFlightTurn` の `exec.agentSess.Close()` を `closeAgentSession` に置き換える。
*   **Logic**: Close 上限超過後も terminal 追記、reconcile、UnregisterIf、active session / exec cancel 解除を行う。

#### [MODIFY] [shared/libs/go/agentservice/handler.go](shared/libs/go/agentservice/handler.go)

*   **Description**: `finishExecution` と `closeAttempt` の Close を上限付きにする。`handleCancel` / `handleTerminate` は turn gate を `defer unlock()` で解放したまま、停止処理が上限内に戻る。
*   **Logic**:
    *   `finishExecution` の `agentSess.Close()` を `closeAgentSession` に置き換える。stopped exec の早期 return は維持する。
    *   cancel 成功時は session id を残し、status を `error`、error を `turn cancelled` にする現行契約を維持する。
    *   terminate は停止後に `closed` にする現行契約を維持する。
    *   Close 上限超過時は Warn `agent session close timed out` を残し、HTTP は成功応答を返す。仕様 T2「上限超過時も呼び出し元が待ち続けない」。

#### [MODIFY] [shared/libs/go/agentservice/handler_session.go](shared/libs/go/agentservice/handler_session.go)

*   **Description**: PATCH 自体の busy 判定は維持する。cancel/terminate が登録を外せば、後続 PATCH は busy にならない。
*   **Logic**: gate 取得は現行の `turnGates.Lock`。cancel が上限内に戻れば gate も解放される。PATCH に別の Close 待ちは足さない。

#### [MODIFY] [shared/libs/go/agentservice/handler_cancel_test.go](shared/libs/go/agentservice/handler_cancel_test.go)

*   **Description**: 既存 cancel / terminate 契約の回帰を維持する。
*   **Logic**: `TestHandleCancel_KeepsSessionIDNonClosed`、`TestHandleCancel_DoesNotStartReplanTurnAndNextTurnCompletes`、`TestHandleTerminate_InFlightTurnStaysClosed` を変更しない。

#### [MODIFY] [shared/libs/go/agentservice/turn_lifecycle_internal_test.go](shared/libs/go/agentservice/turn_lifecycle_internal_test.go)

*   **Description**: 既存 drain timeout の markStopped テストを維持する。Close 即時完了の現行経路が壊れないことを確認する。

### 4. Documentation

#### [MODIFY] [docs/reference-manual-web-apis.md](docs/reference-manual-web-apis.md)

*   **更新内容**: Cancel / Terminate 節に、サーバは agent session Close を既定 10 秒で打ち切り、その後も HTTP 応答と登録解除を行う旨を追記する。cancel が session を閉じない契約は変えない。

## Step-by-Step Implementation Guide

1. [x] **Claude Wait tests (FAIL first)**: `claudecode/process_wait_internal_test.go` を追加した。Windows では現行 Stop が Wait せず taskkill するため、この層のレッドは再現できなかった。失敗理由は環境不調ではなく、OS 経路の差である。
2. [x] **Claude Wait implement**: `process.go` に `ensureWait` / `waitResult` / `normalizeWaitErr` を入れ、stdout の `cmd.Wait()` と `stopOnceBody` の二重 Wait を除去する。
3. [x] **Claude Wait tests PASS**: 手順 1 のテストと既存 lifecycle テストが通ることを確認する。
4. [x] **Codex Wait tests (FAIL first)**: `codex/process_wait_internal_test.go` を追加した。Windows では手順 1 と同じ理由でレッドは再現できなかった。
5. [x] **Codex Wait implement**: Claude と同じ Wait 契約を `codex/process.go` に入れる。
6. [x] **Codex Wait tests PASS**: 手順 4 のテストが通ることを確認する。
7. [x] **agentservice close-timeout tests (FAIL first)**: `close_timeout_test.go` を追加し、Close ブロック時に drain / cancel / terminate が戻らないことで失敗することを確認する。
8. [x] **agentservice close-timeout implement**: `WithSessionCloseTimeout`、`closeAgentSession`、drain / stop / finish / cancel / terminate の Close 置換を入れる。
9. [x] **agentservice tests PASS**: 新規テストと既存 cancel 回帰が通ることを確認する。
10. [x] **Docs**: `docs/reference-manual-web-apis.md` の Cancel / Terminate に上限を追記する。
11. [x] **Verify**: Verification Plan の build と selective integration を実行した。途中、`cmd.Wait()` を Start 直後に始めると `StdoutPipe` が閉じ、live cancel 後の次ターンが `stdout read error` で error のまま残った。Wait は stdout/stderr 読み切り後に開始するよう直し、再検証した。
12. [x] **総合判定**: 全テスト成功後、本計画末尾に総合判定結果を書いた。
13. [ ] **Commit / far-knowledge / push**: 意味単位で commit する。全成功後に record-far-knowledge を行い、`git push` する。

## Verification Plan

### Automated Verification

Windows（本環境）:

1. **Build & Unit Tests**:

```bash
./scripts/process/build.sh
```

2. **Integration（cancel / terminate 回帰）**:

```bash
./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestHandleCancel|TestHandleTerminate|CancelTurn|Heartbeat"
```

3. **Integration（live cancel。CLI と vault がある場合）**:

```bash
./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestLive.*Cancel|Heartbeat"
```

> 注: 現行 `integration_test.sh` は `--categories` を持たないため、`--specify` のみを使う。全件実行はしない。

Linux / Remote-SSH の場合:

```bash
./scripts/process/build.sh --skip-etc
xvfb-run -a ./scripts/process/integration_test.sh --specify "TestHandleCancel|TestHandleTerminate|CancelTurn|Heartbeat"
```

*   **Log Verification**: drain timeout の既存 Warn `SSE drain timed out; stopping agent process` が残ること。Close 上限超過時は `agent session close timed out`、Stop の回収待ち超過時は `process stop wait timed out` が出ること。

### E2E Tests

本変更は HTTP cancel / process Stop の内部契約である。既存の live cancel テスト `tests/tool_heartbeat_cancel_live_test.go` を回帰として使う。新規の画面 E2E は不要（GUI 変更なし）。Close が無限に戻らないことの再現は、実 CLI では安定して作れないため、`blockingCloseSession` の httptest を正とする。

#### [NEW] [shared/libs/go/agentservice/close_timeout_test.go](shared/libs/go/agentservice/close_timeout_test.go)

*   **テストケース**: `TestHandleCancel_ReturnsWhenCloseBlocks` ほか上記 5 件
*   **検証ポイント**: Close がブロックしても HTTP が上限内に戻り、`followable=false`、gate 解放、次ターン可能

### テスト項目設計（ボトムアップ）とセルフレビュー

| 順序 | 層 | テスト |
| :--- | :--- | :--- |
| 1 | C: ProcessManager Wait / Stop | `TestProcessManager_StopAfterProcessExit` / `ConcurrentStop` / 既存冪等 |
| 2 | B: session Close Once | `TestClaudeSession_ConcurrentClose` / `TestCodexSession_ConcurrentClose` |
| 3 | A: drain / cancel / terminate HTTP | `close_timeout_test.go` と既存 cancel 契約 |

観点チェックリスト (§8.3): 1 正常系（Stop / cancel 成功）✅、2 異常・境界（プロセス終了後、Close ブロック、同時 Close）✅、3 外部連携（実プロセス Stop）✅、4 データ一貫性 N/A、5 状態遷移（followable / closed / 次ターン）✅、6 設定（timeout option）✅、7 副作用（登録残留なし）✅。

**セルフレビュー (§8.4)**:

1. **網羅性**: Wait 一本化、Close 上限、登録解除、gate、既存 cancel 契約を積めば、T1–T5 と受け入れ 1–9 を言い切れる。R1–R7 は対象外と明記済み。
2. **証拠**: 戻ったことだけでなく、経過時間、`followable`、HTTP status、次メッセージ成功まで見る。
3. **迂回排除**: stub Close が実際にブロックしたことを `closed` フラグで確認し、timeout 経路を通ったことを見る。
4. **依存**: ProcessManager → session Close → agentservice HTTP の順で積み上げる。

### 総合判定プロセス

全テスト成功後、testing-rules の総合判定に従い、本計画書末尾へ「総合判定結果」を追記する。

## Documentation

#### [MODIFY] [docs/reference-manual-web-apis.md](docs/reference-manual-web-apis.md)

*   **更新内容**: Cancel / Terminate が Close 待ちを既定 10 秒で打ち切ることを追記する。

### 総合判定結果

**判定**: ⚠️ 条件付き確認完了

#### テスト結果サマリ
- 全テスト数: 1714 件（build 単体 1708 件 + 指定統合 6 件。`--specify "TestHandleCancel|TestHandleTerminate|CancelTurn|Heartbeat"` は Heartbeat 2 件、`--specify "TestLive.*Cancel|Heartbeat"` は 4 件）
- 成功: 1711 件
- 失敗: 0 件
- 事実上スキップ: 3 件（build ログの既存 SKIP。本変更の対象外）

#### チェック項目の結果
| # | チェック項目 | 結果 | 備考 |
|---|------------|------|------|
| 1 | スキップされたテスト | ⚠️ | `TestBifrostClient_GenerateMessage_Integration`、`TestValidateTrackerState_ProcessAlive`、`TestRunBackgroundProcess_Success` が SKIP。Issue 76 の新規・回帰テストは SKIP していない |
| 2 | 部分的なエラー | ✅ | 対象テストは PASS。live cancel 成功ログに `stdout read error: file already closed` は出ていない。Codex の一時ディレクトリ PATH alias WARNING は既存の CLI 警告 |
| 3 | 迂回処理による偽成功 | ✅ | Close ブロック試験は stub の `closed` フラグで timeout 経路を確認。live cancel は result 後に session が `completed` になることを確認 |
| 4 | アダプタ・コンフィグの誤適用 | ✅ | agentservice 試験は stub / blocking Close。live 試験は実 Codex / Claude CLI |
| 5 | テスト間の依存・順序問題 | ✅ | ProcessManager、Close timeout、cancel 回帰、live cancel を個別にも実行して同じ成功を確認 |
| 6 | カバレッジの妥当性 | ✅ | T1–T5 の単体と、受け入れ 9 の既存 cancel 契約、live cancel / terminate を実行 |
| 7 | 外部システムの状態 | ✅ | Git Bash 上の Windows Go。`sh` は Git `usr/bin`。live 試験時に Codex / Claude CLI と vault キーが利用可能だった |

#### 判定理由
Issue 76 の Tern 側 T1–T5 は、単体・結合・live cancel まで成功した。途中で見つかった `StdoutPipe` と早期 `cmd.Wait()` の競合は、パイプ読み切り後に Wait する修正と回帰テストで塞いだ。cardbot R1–R7 は本リポジトリの対象外。判定を条件付きにした理由は、build に本変更と無関係な既存 SKIP が 3 件残っていることだけである。
