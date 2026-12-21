# 001-Stop-Wait-After-Pipe-Drain

> **Source Specification**: [001-Stop-Wait-After-Pipe-Drain.md](../ideas/001-Stop-Wait-After-Pipe-Drain.md)
>
> **Related Issue**: [#76](https://github.com/axsh/arctic-tern/issues/76)

## Goal Description

仕様 001 を実装する。Claude / Codex の `ProcessManager` は、`StdoutPipe` / `StderrPipe` 使用時、pipe 読み切り前に `cmd.Wait()` を開始しない。`Stop` の待ちが上限を超えても同じである。`Stop` 自体は上限内に戻る。cancel 停止中の scanner は、停止済み context で受けた `file already closed` を turn の `stdout read error` にしない。cardbot R1–R7 は実装しない。

## User Review Required

None.

## Requirement Traceability

| Requirement (from Spec) | Implementation Point (Section/File) |
| :--- | :--- |
| S1 pipe 読み切り前に Wait しない。Stop 上限超過後も同じ | Proposed Changes > Claude/Codex `waitResult` / `ensureWait`。`Stop` は pipe 未完了なら `waitResult` しない |
| S2 Stop は上限内に戻る。冪等性維持 | Proposed Changes > `stopOnceBody`。テスト内で Stop 10 秒以内。既存 ConcurrentStop / StopIdempotent |
| S3 Stop 復帰後も stdout Read が `file already closed` にならない | 新規 `TestProcessManager_StopDoesNotCloseStdoutBeforeDrain` |
| S4 停止済み context の scanner Read エラーを EventError にしない | Proposed Changes > stdout scanner の `scanner.Err()` 分岐 |
| S5 仕様 000 の回帰維持 | 既存 Wait / Close / cancel 試験と live cancel |
| 受け入れ 1 現行コードで新規試験が失敗 | Step 1 / 4 のレッド確認 |
| 受け入れ 2–5 修正後の Read / Stop / Wait | Step 3 / 6 と新規試験 |
| 受け入れ 6 仕様 000 回帰 | Verification Plan の build |
| 受け入れ 7 live resume | Verification Plan の `--specify "TestLive.*Cancel\|Heartbeat"` |
| 受け入れ 8 cardbot | 先送り。仕様どおり対象外 |
| O1 打ち切りログの区別 | 任意。本計画では既存 Warn 本文を維持する |
| O2 EOF 遅延の OS 調査 | 任意。本計画の合格条件に含めない |

## Proposed Changes

計画の記述順は planning-rules に従い、各コンポーネントで `_test.go` を先に置く。

### 1. Claude ProcessManager

#### [MODIFY] [shared/libs/go/codingagent/claudecode/process_wait_internal_test.go](shared/libs/go/codingagent/claudecode/process_wait_internal_test.go)

*   **Description**: S3 のレッド試験を先に追加する。現行コードでは Stop が pipe 未完了のまま Wait するため失敗することを確認する。
*   **Technical Design**:

```go
func TestProcessManager_StopDoesNotCloseStdoutBeforeDrain(t *testing.T) {
    // Start a long-lived process with StdoutPipe.
    // Windows: ping -n 30 127.0.0.1
    // Unix: sleep 30
    // Build ProcessManager with pipesDone, but do not read stdout yet.
    // Call Stop and require it returns within 10s.
    // After Stop returns, read the stdout pipe with a short deadline.
    // Current code: Wait closes the pipe, Read fails with "file already closed".
    // Fixed code: Read succeeds or reaches EOF, and must not be "file already closed".
    // Then drain remaining bytes, markPipesDone, waitResult.
}
```

*   **Logic**:
    *   reader を遅らせ、`markPipesDone` しないまま `Stop` する。
    *   `Stop` 復帰後の Read エラー文字列に `file already closed` が含まれたら失敗とする。
    *   修正後は Read 成功または EOF を許し、その後 `markPipesDone` と `waitResult(5s)` が完了することを見る。
    *   既存 `TestProcessManager_StdoutPipeReadableAfterProcessExit` は変更しない。

#### [MODIFY] [shared/libs/go/codingagent/claudecode/process.go](shared/libs/go/codingagent/claudecode/process.go)

*   **Description**: `waitResult` が `pipesDone` 完了前に `cmd.Wait()` を始めないようにする。`Stop` は pipe 未完了なら Wait せず戻る。scanner は停止済みなら Read エラーを EventError にしない。
*   **Technical Design**:

```go
func (pm *ProcessManager) waitResult(timeout time.Duration) (error, bool) {
    if pm.pipesDone != nil {
        if !pm.waitPipes(timeout) {
            return nil, false
        }
    }
    pm.ensureWait()
    // existing timeout wait on waitDone
}

func (pm *ProcessManager) stopOnceBody() error {
    // Windows:
    //   taskkill, cancel, then
    //   if !waitPipes(forceKillWaitTimeout) {
    //       Warn process stop wait timed out
    //       return nil // do not call waitResult
    //   }
    //   waitResult(forceKillWaitTimeout)
    // Unix:
    //   SIGTERM, waitPipes(graceful)
    //   if pipes done, waitResult(graceful)
    //   else cancel, waitPipes(force)
    //   if pipes still not done { Warn; return without waitResult }
    //   waitResult(force)
}
```

*   **Logic**:
    *   `pipesDone == nil` の ProcessManager は StdoutPipe を使わないので、現行どおり直ちに Wait してよい。`newTestPM` がこれに当たる。
    *   stdout ループは `markPipesDone` のあと `waitResult(0)` する。その時点で pipe 待ちは即完了し、Wait が始まる。
    *   `Stop` が pipe 未完了で戻ったあと、stdout ループが読み切って `waitResult(0)` すればプロセスは回収される。
    *   stdout scanner の `scanner.Err()` 分岐は、先に `procCtx.Err() != nil` を見る。cancel 済みなら Warn だけ残し、EventError を送らない。

### 2. Codex ProcessManager

#### [MODIFY] [shared/libs/go/codingagent/codex/process_wait_internal_test.go](shared/libs/go/codingagent/codex/process_wait_internal_test.go)

*   **Description**: Claude と同じ `TestProcessManager_StopDoesNotCloseStdoutBeforeDrain` を追加する。
*   **Logic**: Claude 側と同じ手順、同じ失敗理由、同じ合格条件。

#### [MODIFY] [shared/libs/go/codingagent/codex/process.go](shared/libs/go/codingagent/codex/process.go)

*   **Description**: Claude と同じ Wait 開始条件、Stop 打ち切り、scanner 分岐を入れる。
*   **Logic**: `waitResult`、Windows / Unix の `stopOnceBody`、stdout の `scanner.Err()` を Claude と同じ契約にする。CODEX_HOME 掃除は現行どおり Stop 末尾で行う。pipe 未完了で Stop が戻っても、掃除自体は行う。

## Step-by-Step Implementation Guide

1. [x] **Claude red test**: `claudecode/process_wait_internal_test.go` に `TestProcessManager_StopDoesNotCloseStdoutBeforeDrain` を追加する。現行コードで実行し、`file already closed` で失敗することを確認する。失敗理由が環境不調ではないことを記録する。
2. [x] **Claude implement**: `claudecode/process.go` の `waitResult`、`stopOnceBody`、stdout scanner 分岐を直す。
3. [x] **Claude green**: 手順 1 の試験と既存 Wait / Stop 試験が通ることを確認する。
4. [x] **Codex red test**: `codex/process_wait_internal_test.go` に同じ試験を追加し、現行 Codex コードで失敗することを確認する。
5. [x] **Codex implement**: `codex/process.go` に Claude と同じ契約を入れる。
6. [x] **Codex green**: 手順 4 の試験が通ることを確認する。
7. [x] **Verify**: Verification Plan の build と live cancel 回帰を実行する。
8. [x] **総合判定**: 全テスト成功後、本計画末尾に総合判定結果を書く。
9. [/] **Commit / far-knowledge / push**: 意味単位で commit する。全成功後に record-far-knowledge を行い、`git push` する。

レッド確認は TDD の開発中確認であり、最終検証の代替にはしない。

## Verification Plan

### Automated Verification

Windows（本環境）:

1. **Build & Unit Tests**:

```bash
./scripts/process/build.sh
```

2. **Integration（live cancel 回帰）**:

```bash
./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestLive.*Cancel|Heartbeat"
```

Linux / Remote-SSH の場合:

```bash
./scripts/process/build.sh --skip-etc
xvfb-run -a ./scripts/process/integration_test.sh --specify "TestLive.*Cancel|Heartbeat"
```

*   **Log Verification**: 修正後の live cancel 成功ログに `stdout read error: file already closed` および scanner の `file already closed` が出ないこと。`Stop` の pipe 待ち打ち切り Warn が出ても、その直後に scanner の `file already closed` が続いてはならない。

### E2E Tests

本変更は ProcessManager の Stop / Wait / pipe 契約である。画面 E2E は不要。既存 live cancel `tests/tool_heartbeat_cancel_live_test.go` を回帰に使う。失敗ケースの正は、実 CLI に依存しない `TestProcessManager_StopDoesNotCloseStdoutBeforeDrain` とする。

### テスト項目設計（ボトムアップ）とセルフレビュー

| 順序 | 層 | テスト |
| :--- | :--- | :--- |
| 1 | C: Stop 後も pipe が Wait で閉じない | `TestProcessManager_StopDoesNotCloseStdoutBeforeDrain` |
| 2 | B: 既存 Wait / Stop / Close | `StdoutPipeReadableAfterProcessExit` / `ConcurrentStop` / session Close |
| 3 | A: live cancel resume | `TestLiveTurnCancel_CodexResume` |

観点チェックリスト: 1 正常系（読み切り後 Wait）既存試験、2 異常・境界（Stop 打ち切り後の Read）新規試験、3 外部連携（実プロセス Stop）新規試験、4 データ一貫性 N/A、5 状態遷移（cancel 後 resume）live、6 設定 N/A、7 副作用（pipe 早期 close なし）新規試験。

**セルフレビュー**:

1. **網羅性**: 新規試験がレッドになり、修正後に Read が閉じられず、Stop が戻り、Wait が後から完了すれば、S1–S3 を言い切れる。S4 は scanner 分岐と live ログで見る。
2. **証拠**: Stop の復帰時間、Read エラー文字列、その後の `waitResult` 完了まで見る。
3. **迂回排除**: 試験は実 `StdoutPipe` を使い、stub で pipe close を偽装しない。
4. **依存**: ProcessManager 単体が通ってから live cancel を見る。

### 総合判定プロセス

全テスト成功後、testing-rules の総合判定に従い、本計画書末尾へ「総合判定結果」を追記する。

## Documentation

公開 API 文書の Cancel / Terminate 上限は仕様 000 で更新済みであり、本計画では変更しない。

### レッド記録

現行コード（修正前）で次を実行した。

```bash
cd shared/libs/go
go test ./codingagent/claudecode/ ./codingagent/codex/ -count=1 -v -run 'TestProcessManager_StopDoesNotCloseStdoutBeforeDrain'
```

* Claude: `process stop wait timed out timeout=5s` のあと `stdout closed before drain: read |0: file already closed`（5.56s）。失敗理由は Stop 打ち切り後の Wait による pipe close であり、環境不調ではない。
* Codex: 同じ Warn のあと `stdout closed before drain: read |0: file already closed`（5.55s）。

### 総合判定結果

**判定**: ⚠️ 条件付き確認完了

#### テスト結果サマリ
- 全テスト数: 1714 件（build 単体 1710 件相当のうち PASS 1707 + SKIP 3、指定統合 4 件）
- 成功: 1711 件（単体 PASS 1707 + 統合 4）
- 失敗: 0 件
- 事実上スキップ: 3 件（build ログの既存 SKIP。本変更の対象外）

#### チェック項目の結果
| # | チェック項目 | 結果 | 備考 |
|---|------------|------|------|
| 1 | スキップされたテスト | ⚠️ | `TestBifrostClient_GenerateMessage_Integration`、`TestValidateTrackerState_ProcessAlive`、`TestRunBackgroundProcess_Success` が SKIP。本仕様の新規・回帰テストは SKIP していない |
| 2 | 部分的なエラー | ✅ | 新規試験は修正前に `file already closed` で失敗し、修正後は PASS。live cancel を 2 回実行し、両回とも `file already closed` / `stdout read error` / `process stop wait timed out` は出ていない。Codex の一時ディレクトリ PATH alias WARNING は既存の CLI 警告 |
| 3 | 迂回処理による偽成功 | ✅ | 新規試験は実 StdoutPipe を使い、Stop 復帰後の Read が閉じられていないことを見る。live cancel は result 後に resume が `[DONE]` まで進む |
| 4 | アダプタ・コンフィグの誤適用 | ✅ | 単体は Claude / Codex の ProcessManager。live は実 Codex / Claude CLI |
| 5 | テスト間の依存・順序問題 | ✅ | 新規試験、既存 Wait / Stop / Close、build、live を個別にも実行して同じ成功を確認 |
| 6 | カバレッジの妥当性 | ✅ | S1–S5 の単体と、受け入れの live cancel resume を実行。cardbot R1–R7 は対象外 |
| 7 | 外部システムの状態 | ✅ | Git Bash 上の Windows Go。live 試験時に Codex / Claude CLI と vault キーが利用可能だった |

#### 判定理由
仕様 001 の Stop 打ち切り後も pipe 読み切り前に Wait しない契約は、レッド試験の再現、修正後の単体、全体ビルド、live cancel 2 回まで成功した。判定を条件付きにした理由は、build に本変更と無関係な既存 SKIP が 3 件残っていることだけである。
