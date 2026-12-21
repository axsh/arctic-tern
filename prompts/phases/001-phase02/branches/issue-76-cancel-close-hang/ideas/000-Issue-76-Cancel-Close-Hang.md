# 000: Issue #76 — cancel_turn 後の Claude Close 待ち停止

> **関連 Issue**: [axsh/arctic-tern#76](https://github.com/axsh/arctic-tern/issues/76)
>
> **対象リポジトリ**: 本仕様の実装対象は `axsh/arctic-tern`（Tern 側の根治 T1–T5）。封じ込め R1–R7 は下流の `axsh/kanban-demo`（cardbot / Kanban）側の要件として記録する。
>
> **調査時点の制約**: `axsh/kanban-demo` は本作業環境から取得できなかった（GitHub 上は 404）。cardbot のファイル名・関数名は Issue 本文の記述に依拠する。Issue が参照する仕様書 153（`prompts/phases/000-foundation/branches/main/ideas/153-Card-Job-Hung-Cancel-Containment.md`）も kanban-demo 側の文書であり、本リポジトリには存在しない。

## 背景 (Background)

カード `f4850fc6-e994-4f4b-baf4-40fd6e417b68` の再実行ジョブが、`cancel_turn` のあと戻らず、画面上は無応答に見える。runner プロセス自体は生きている。Issue #76 は 2026-12-21 に採取したログと Delve スタックの解析記録であり、作成時点で実装は未着手である。

本リポジトリの現行コードを読むと、Claude Code / Codex の停止経路は次の組み合わせになっている。

1. 標準出力ループが終了処理で `cmd.Wait()` を呼ぶ。
2. `ProcessManager.Stop` も別 goroutine で `cmd.Wait()` を呼び、猶予後の強制終了のあと `return <-done` で期限なく待つ。
3. `claudeSession.Close` / 同等の session Close は `sync.Once` で `Stop` を一度だけ走らせる。後続の Close は Once の完了を待つ。
4. `handleCancel` は `stopInFlightTurn` 内で `agentSess.Close()` が戻るまで HTTP 応答を返さない。
5. `stopExecOnDrainTimeout` は `Close` が戻ったあとに実行登録を外す。

この結果、先行ターンの Close が戻らないと、drain timeout と再実行の cancel が同じ Once 待ちに入り、実行登録が残る。cardbot の `CancelTurn` は Tern クライアントを `WithNoTimeout()` で使うため、cancel HTTP の待ちにも期限が無い。

### 観測された対象

| 項目 | 値 |
| :--- | :--- |
| 下流リポジトリ | `axsh/kanban-demo` |
| ボード | `31373e34-bdef-4df9-b328-53c95176689c` |
| カード | `f4850fc6-e994-4f4b-baf4-40fd6e417b68` |
| Agent VM | `i-071340d7c969761e1` |
| runner | PID `7737`、`NRestarts=0` |
| Tern セッション | `4669ec71efe951396df83121a24ea780` |
| 再実行 Agent ジョブ | `c543956c-100c-4636-bb7c-38870c766999` |
| 再実行 Kanban ジョブ | `0618426a-48c5-4ef0-bd25-f894cc32f0d2` |

### 観測された流れ

1. `2026-12-20T22:05:18Z`、前回ジョブ `75dac7bb-c880-49de-adb6-3716f27dbfc3` が `waitid: no child processes` で失敗する。
2. `22:06:48Z`、Tern の drain timeout が `SSE drain timed out; stopping agent process` を出し、`Close` を始める。
3. `23:57:26Z`、再実行ジョブが同じ Tern セッションを resume する。
4. 残ターンを follow したあと、`config_dir` 更新が busy になり、`cancel_turn` を出す。
5. journal はその行のまま増えず、再実行ジョブは `running`、作業ログは `job started` のまま残る。

2026-12-21 14:19–14:25 JST 時点でも、runner は healthy、Claude / Codex プロセスは無く、セッションは `status=error` / `error=waitid: no child processes` / `followable=true` のままだった。

### 現行コード上の停止経路

| 層 | ファイル | 関数 | 現行の振る舞い |
| :--- | :--- | :--- | :--- |
| Claude 起動 | `shared/libs/go/codingagent/claudecode/process.go` | `StartProcess` | `exec.CommandContext` で起動し、stdout ループ末尾で `cmd.Wait()` する |
| Claude 停止 | 同上 | `ProcessManager.Stop` / `stopOnceBody` | Unix では SIGTERM 後に **別の** `cmd.Wait()` を起動し、5 秒後に `cancel()` して `return <-done` する |
| Claude session | `shared/libs/go/codingagent/claudecode/adapter.go` | `claudeSession.Close` | `sync.Once` で `pm.Stop()` を呼ぶ |
| Codex 停止 | `shared/libs/go/codingagent/codex/process.go` | `StartProcess` / `stopOnceBody` | Claude と同じ二重 Wait と unbounded `<-done` |
| drain timeout | `shared/libs/go/agentservice/handler_retry.go` | `stopExecOnDrainTimeout` | `Close` の完了後に `UnregisterIf` する |
| 通常終了 | `shared/libs/go/agentservice/handler.go` | `finishExecution` | 未停止の実行では `Close` の完了後に登録を外す |
| cancel | `shared/libs/go/agentservice/handler.go` | `handleCancel` | turn gate 取得後、`stopInFlightTurn` が戻るまで応答しない |
| 停止本体 | `shared/libs/go/agentservice/turn_stop.go` | `stopInFlightTurn` | `Close` のあとで terminal 追記と登録解除を行う |
| terminate | `shared/libs/go/agentservice/handler.go` | `handleTerminate` | 同じく `stopInFlightTurn` に依存する |
| PATCH | `shared/libs/go/agentservice/handler_session.go` | `handlePatchSession` | 実行登録が残っていれば HTTP 409 `session busy` |
| client | `client/v1/session.go` / `client/v1/client.go` | `Session.CancelTurn` / `WithNoTimeout` | 呼び出し側 context に依存する。`WithNoTimeout()` は HTTP client timeout を 0 にする |

Issue の Delve 記録では、停止位置は次の入れ子だった。

1. 元ターンの `runTurn` が `finishExecution` を呼び、`claudeSession.Close` と `ProcessManager.Stop` に入る。
2. `stopOnceBody` が `cmd.Wait()` の終了を待つ。Issue 採取時の行は `process.go:446` の `return <-done`。現行ソースでも同じ unbounded wait が `shared/libs/go/codingagent/claudecode/process.go` にある。
3. その `Wait` が `os/exec.(*Cmd).Wait` で待つ。Issue では `exec.go:952` の `<-c.ctxResult`。
4. drain timeout の `stopExecOnDrainTimeout` が、先に入った `claudeSession.Close` の `sync.Once` 完了を待つ。
5. 再実行の `handleCancel` も同じ `sync.Once` の完了を待つ。
6. runner の `TernBackend.CancelTurn` は、その cancel HTTP 応答を待つ。クライアントは `WithNoTimeout()`。

`finishExecution` は `Close` のあとで実行登録を外す。`Close` が戻っていないため、セッションは `followable=true` のまま残る。採取時点の OS 待ちは futex と epoll だけで、`waitid` 待ちのスレッドは無かった。待ちの本体は Go のチャネルと `sync.Once` である。

未確認のまま残っている点（Issue 本文）:

- 稼働中の `Cmd.ProcessState` が本当に nil か
- `runTurn` が `finishExecution` を呼んだ分岐。Delve の行は `handler_retry.go:381` だが、セッション記録は `status=error`

停止位置の確定には、この未確認点は不要である。

### 画面が無応答に見える理由（下流）

- Agent の 120 秒停滞検知は、`startCardTurn` が戻ったあとのストリームを見る。今回はターン開始前で止まっている。
- Kanban の session check は、Agent ジョブが `running` なら監視を続ける。
- health は HTTP 応答を見る。ジョブ停止は見ない。
- `job_timeout_seconds` は 0 で、壁時計は無効。
- ジョブ開始経路の `CancelTurn` はジョブ context のまま呼ばれ、Tern クライアントは `WithNoTimeout()`。stall 失敗時の cancel だけが 5 秒 timeout を持つ。

### 本仕様で決めること

| 項目 | 決定 |
| :--- | :--- |
| 本リポジトリの実装範囲 | Tern の T1–T5。Claude Code と Codex の ProcessManager を同じ停止契約に揃える |
| 下流の記録範囲 | cardbot / Kanban の R1–R7。実装は kanban-demo 側 |
| Wait の所有者 | `cmd.Wait()` は ProcessManager だけが一度呼ぶ。stdout ループと `Stop` が同時に `Wait` しない |
| 停止の上限 | `Stop` / `Close` / cancel / terminate / drain timeout の待ちに上限を置く。上限後も呼び出し元は戻る |
| HTTP cancel | サーバ側が Close 完了を無限に待たない。クライアントの `WithNoTimeout()` だけに依存しない |
| スコープ外 | 稼働中カード `f4850fc6` の復旧操作、origin URL 付け替え（仕様 152）、Voice Demo の barge-in 方針変更 |

---

## 原因分析

### 直接原因

Unix 上の `ProcessManager.stopOnceBody` は、stdout ループが既に `cmd.Wait()` している最中でも、もう一度 `cmd.Wait()` する。Go の `Cmd.Wait` は同時呼び出しを許さない。本環境（Windows / Go 1.27.4）で確認したところ、

- 先の `Wait` が完了したあとの二度目の `Wait` は、直ちに `exec: Wait was already called` を返した。
- **同時に二本目の `Wait` を出すと、一本目が戻っても二本目は 3 秒以内に戻らなかった。**

Issue の Delve が示した「プロセスは既に無いのに `Stop` 側の `Wait` が `<-c.ctxResult` で待つ」状態は、この同時 Wait と整合する。前回ターンの `waitid: no child processes` は、既に回収済みのプロセスへ再度 wait した痕跡として読める。ただし `ProcessState` は未確認なので、ECHILD の読みは仮説として残す。

加えて、猶予時間経過後の `return <-done` に期限が無い。同時 Wait が戻らない限り、`Stop` も `claudeSession.Close` の `sync.Once` も完了しない。

### 増幅経路

```mermaid
sequenceDiagram
    participant Turn as 元ターン runTurn
    participant Drain as drain timeout
    participant Close as claudeSession.Close
    participant Stop as ProcessManager.Stop
    participant Cancel as 再実行 handleCancel
    participant Card as cardbot CancelTurn

    Turn->>Close: finishExecution が Close
    Close->>Stop: sync.Once で Stop
    Stop--xStop: 二重 Wait / unbounded <-done
    Drain->>Close: 同じ Once の完了待ち
    Note over Drain: Close 後に Unregister するため followable が残る
    Card->>Cancel: POST /cancel（WithNoTimeout）
    Cancel->>Close: stopInFlightTurn が同じ Once を待つ
    Note over Card: cancel HTTP が戻らず job は running のまま
```

1. **T1**: `stopExecOnDrainTimeout` と `finishExecution` は Close 完了後に登録を外す。Close が戻らないと `followable=true` が残る。
2. **T2**: `handleCancel` は Close 完了まで HTTP を返さない。
3. **T3**: プロセス不在や先行 Wait があっても、`Stop` は直ちに成功または即時失敗として戻らない。
4. **T4**: 登録が残った error セッションを resume すると、PATCH が busy になり、続く cancel も Close 待ちで止まる。新しいターンは始まらない。
5. **T5**: `handleCancel` は turn gate 取得後に Close 待ちへ入る。Close が戻らない限り、停止処理としての gate 解放も完了しない。

Windows の `stopOnceBody` は `taskkill` 後に Wait せず戻る。今回の hang は Unix 経路の問題である。ただし Codex も同じ Unix 停止を持つため、修正は Claude 専用にしない。

---

## 要件 (Requirements)

### 必須要件 (Must) — Tern 根治 T1–T5

#### T1: drain timeout の停止処理は、Close が戻らなくても実行登録を外す

- `stopExecOnDrainTimeout` は、対象 execution の `Close` 待ちが上限を超えても、その execution がまだ登録の所有者なら実行登録・active session・exec cancel を外すこと。
- 登録解除後、セッション GET の `followable` は false になること。
- 既存の Warn 本文 `SSE drain timed out; stopping agent process` と terminal content `client drain timeout` は維持すること。
- 後継 execution に置き換わっている場合は、現行どおり drain timeout を無視すること。

#### T2: cancel / terminate HTTP は、Close 完了を無限に待たず、上限時間で応答する

- `handleCancel` と `handleTerminate` は、`stopInFlightTurn` 内の Close が戻らなくても、上限時間内に HTTP 応答を返すこと。
- 既定の上限は 10 秒とする。これは ProcessManager の猶予 5 秒に、強制終了後の余裕を足した値である。
- cancel 成功時の既存契約は維持する。session id は残し、status は `closed` にしない。terminate は `closed` にする。
- 上限超過時も、呼び出し元が待ち続けないこと。cancel はセッションを再利用可能な非 active 状態へ進め、terminate は closed へ進める。エラー詳細はログに残す。

#### T3: プロセス不在・回収済み・Wait 済みなら、Stop / Wait を成功扱いか即時失敗として戻す

- `claudecode.ProcessManager` と `codex.ProcessManager` は、`cmd.Wait()` を同時に二度呼ばないこと。
- stdout ループは自分で `cmd.Wait()` せず、ProcessManager が一度だけ Wait した結果を受け取ること。
- `ProcessState` が既にある、プロセスが既に終了している、`waitid` が ECHILD、または `Wait was already called` のときは、Stop を成功扱いまたは即時失敗として戻すこと。
- 猶予時間経過後の待ちにも上限を置くこと。上限後は `Stop` が戻ること。後続の `Close` が `sync.Once` で待ち続けないこと。
- `Stop` の既存の冪等性（`TestProcessManager_StopIdempotent`）は維持すること。

#### T4: 実行登録が残った error セッションを、新しいターン開始前に回復できる

- `status=error` かつ実行登録が残っているセッションに対し、cancel または terminate が上限時間内に完了すること。
- その後の `PATCH`（`config_dir` 更新を含む）と次の `SendMessage` が、残留 `followable=true` のせいで永久に busy にならないこと。
- cancel 後に同一 session id で次ターンを開始できる既存契約（`TestHandleCancel_DoesNotStartReplanTurnAndNextTurnCompletes`）を維持すること。

#### T5: 停止処理が、プロセス不在でも turn gate を解放する

- `handleCancel` / `handleTerminate` / `handlePatchSession` が取る turn gate は、Close 待ちが上限を超えても解放されること。
- 解放後の cancel / PATCH / 次メッセージが、先行停止の未完了 Close を待ち続けないこと。

### 必須要件 (Must) — cardbot 封じ込め R1–R7

これらは Issue #76 が仕様 153 から引き継いだ下流要件である。実装場所は kanban-demo。Tern が未修正でも、沈黙する `running` を防ぐ。

#### R1: ジョブ開始経路の CancelTurn / TerminateSession に既定 5 秒の上限を付ける

#### R2: `config_dir` busy 時の cancel も同じ上限を使う。最終的に更新できなければジョブを失敗にする

#### R3: `job started` のあと `startCardTurn` が戻らない停滞も、既定 60 秒で失敗にする

#### R4: `followable=true` かつ `error`、または R1 / R3 失敗後は同じセッションの cancel 待ちを続けない。terminate を上限付きで試み、失敗なら次回 resume しない

#### R5: Kanban は、`running` でも作業ログが `job started` から進まないジョブを失敗にする。health ok は失敗を妨げない

#### R6: ターン開始後の 120 秒 stall 検知と、時間内に成功する通常の busy cancel は現行どおり残す

#### R7: ターン開始前に cancel が戻らない場合、health ok はジョブ成功を意味しない、と運用文書へ書く

cardbot は Claude プロセスを直接 Wait / kill しない。Close そのものの完治は Tern 側である。

### 任意要件 (Optional)

- cancel / terminate / drain timeout の上限超過を、一意なログメッセージで区別する。
- live テストで Claude CLI を使い、プロセス強制終了後の cancel が戻ることを確認する。CLI が無い環境では単体テストを正とする。

---

## 実現方針 (Implementation Approach)

### 方針の分割

Issue #76 は解析記録であり、稼働カードの即時復旧手順ではない。修正は次の二層に分ける。

1. **cardbot 封じ込め（R1–R7）**: Tern の Close が再び止まっても、ジョブを `running` のまま沈黙させない。
2. **Tern 根治（T1–T5）**: プロセス不在時の Close / Wait / 実行登録 / cancel HTTP / turn gate を完了させる。

本リポジトリで実装するのは 2 である。1 は下流の受け入れ条件として残す。

### Tern 側の設計

1. **Wait の一本化**  
   `StartProcess` の stdout ループは、パイプ読み取り後に ProcessManager の Wait 結果を待つ。`stopOnceBody` は、まだ Wait していなければ Wait を開始し、既に Wait 中ならその完了を待つ。新しい `cmd.Wait()` を追加しない。

2. **Stop の上限**  
   Unix の graceful 待ち 5 秒は維持する。強制終了後の待ちにも上限を置き、超過したら Stop を戻す。プロセス不在・ECHILD・already waited は停止完了として扱う。

3. **Close の Once を完了させる**  
   `claudeSession.Close` は、Stop が上限内に戻ることに依存する。Stop が戻れば、drain timeout と cancel の Once 待ちも解ける。

4. **登録解除を Close 成功に依存させない**  
   `stopExecOnDrainTimeout`、`stopInFlightTurn`、`finishExecution` は、Close 待ちが上限を超えても、対象 execution が所有者である登録を外す。遅れて戻った Close は登録を復活させない。

5. **HTTP の上限**  
   `handleCancel` と `handleTerminate` は、turn gate を取ったあと停止処理に上限を置く。上限後も gate を解放して応答する。

### 変更対象ファイルと関数

| ファイル | 関数 / 箇所 | 変更内容 |
| :--- | :--- | :--- |
| `shared/libs/go/codingagent/claudecode/process.go` | `StartProcess`、`ProcessManager.Stop`、`stopOnceBody` | Wait の一本化、プロセス不在時の即時復帰、強制終了後 wait の上限 |
| `shared/libs/go/codingagent/codex/process.go` | 同上 | Claude と同じ停止契約 |
| `shared/libs/go/codingagent/claudecode/adapter.go` | `claudeSession.Close` | Stop 完了後に closeHook が走ること。Once が未完了のまま残らないこと |
| `shared/libs/go/codingagent/codex/adapter.go` | session Close | 同上 |
| `shared/libs/go/agentservice/handler_retry.go` | `stopExecOnDrainTimeout` | Close 上限超過後も登録解除 |
| `shared/libs/go/agentservice/handler.go` | `finishExecution`、`handleCancel`、`handleTerminate` | Close / 停止待ちの上限、gate 解放、cancel/terminate の応答保証 |
| `shared/libs/go/agentservice/turn_stop.go` | `stopInFlightTurn` | Close 待ちの上限と、上限後の登録解除 |
| `shared/libs/go/agentservice/handler_session.go` | `handlePatchSession` | 残留登録が回復されたあと busy が解けこと。必要なら gate 待ちの扱いを停止上限と揃える |
| `shared/libs/go/codingagent/claudecode/adapter_lifecycle_internal_test.go` | 既存 Stop / Close テスト | 冪等性と untrack の回帰 |
| `shared/libs/go/codingagent/claudecode/` および `codex/` の新規または既存テスト | Stop / Wait | 同時 Wait しないこと、回収済みプロセスで Stop が戻ること |
| `shared/libs/go/agentservice/handler_cancel_test.go` | cancel / terminate | Close が遅い session でも HTTP が上限内に戻ること |
| `shared/libs/go/agentservice/turn_lifecycle_internal_test.go` | drain timeout | Close が戻らなくても Unregister されること |
| `docs/reference-manual-web-apis.md` | Cancel / Terminate | 上限時間内に応答する旨を必要なら追記 |

下流（本リポジトリでは変更しない。Issue 記載の名前）:

| 想定箇所 | 関数 / 箇所 | 対応要件 |
| :--- | :--- | :--- |
| cardbot Tern backend | `TernBackend.CancelTurn`、ジョブ開始経路の cancel / terminate | R1, R2, R4 |
| cardbot ターン開始 | `startCardTurn` | R3, R6 |
| Kanban session check | `running` かつ `job started` 停滞の失敗判定 | R5 |
| 運用文書 | health ok とジョブ成功の区別 | R7 |

---

## 検証シナリオ (Verification Scenarios)

Issue #76 の観測手順を、修正後の完了イメージとして残す。

1. Claude セッションでターンを開始し、クライアント切断後に drain timeout が `Close` を始める。
2. その時点で Claude プロセスが既に終了している、または `Wait` が回収済みでも、`ProcessManager.Stop` と `claudeSession.Close` が上限時間内に戻る。
3. drain timeout 後、セッション GET は `followable=false` になる。
4. 同じ session を resume し、実行登録が残っていれば PATCH `config_dir` は busy になり得る。その場合の `cancel_turn` は上限時間内に HTTP 200 を返す。
5. cancel 後、journal 相当の停止処理は `cancel_turn` で止まらず、session は非 closed のまま次ターンを受け付ける。
6. terminate を選んだ場合は、同じ Close 待ち条件でも上限時間内に `closed` になる。
7. 下流 cardbot では、cancel が上限を超えたらジョブを失敗にし、health 200 だけを理由に監視を続けない。

---

## 受け入れ条件 (Acceptance Criteria)

1. Unix で、stdout ループの Wait と `Stop` が `cmd.Wait()` を同時に呼ばない。
2. プロセス終了後、または Wait 済みのあとで `Stop` を呼んでも、`Stop` は 10 秒以内に戻る。
3. 同時 Close / Stop でも、`claudeSession.Close` の `sync.Once` 待ちが無限に残らない。
4. drain timeout 後、Close が遅れても実行登録が外れ、`followable` が false になる。
5. `POST .../cancel` と `POST .../terminate` は、Close 待ちがあっても上限時間内に応答する。
6. cancel 後、同一 session id で次ターンを開始できる。terminate 後は `closed` のままである。
7. プロセス不在の error セッションを resume したあと、cancel または terminate で登録を回復でき、PATCH が永久 busy にならない。
8. cancel / terminate / PATCH の turn gate が、Close 未完了を理由に解放されない状態が残らない。
9. 既存の cancel 契約（再計画しない、session を閉じない、次ターンが完了する）が回帰しない。
10. cardbot 側は、本リポジトリの修正とは独立に R1–R7 を満たす。Tern 未修正でもジョブが `running` のまま沈黙しない。

---

## テスト項目 (Testing for the Requirements)

手動確認だけの計画は置かない。cardbot R1–R7 の自動テストは kanban-demo 側で行う。

### 単体テスト

| 要件 | テスト |
| :--- | :--- |
| T3 | Claude / Codex の ProcessManager で、プロセス終了後の `Stop`、Wait 済み後の `Stop`、同時 `Close` が上限内に戻ること |
| T3 | 既存 `TestProcessManager_StopIdempotent` と session Close の untrack |
| T1 | Close がブロックする stub session でも `stopExecOnDrainTimeout` が登録を外すこと |
| T2 / T5 | Close がブロックする stub session でも `POST .../cancel` と `POST .../terminate` が上限内に戻り、gate が解放されること |
| T4 | 登録が残った状態から cancel したあと、PATCH と次メッセージが busy のまま残らないこと |
| 回帰 | `TestHandleCancel_KeepsSessionIDNonClosed`、`TestHandleCancel_DoesNotStartReplanTurnAndNextTurnCompletes`、`TestHandleTerminate_InFlightTurnStaysClosed` |

実行例:

```bash
cd shared/libs/go
go test ./codingagent/claudecode/ ./codingagent/codex/ ./agentservice/ -count=1
```

### ビルド・全体検証

1. ビルド＋単体テスト:

```bash
./scripts/process/build.sh
```

Linux では `./scripts/process/build.sh --skip-etc` とする。

2. cancel 回帰の統合テスト:

```bash
./scripts/process/integration_test.sh --specify "TestHandleCancel|TestHandleTerminate|CancelTurn"
```

3. ライブ cancel（CLI と vault がある環境のみ）:

```bash
./scripts/process/integration_test.sh --specify "TestLive.*Cancel|Heartbeat"
```

全カテゴリ一括の `integration_test.sh` は本仕様の開発中検証には使わない。

---

## 参考

- Issue: [axsh/arctic-tern#76](https://github.com/axsh/arctic-tern/issues/76)
- 既存 cancel 契約: [000-Live-E2E-Tool-Heartbeat-And-Turn-Cancel.md](prompts/phases/001-phase02/branches/feat-tool-heartbeat-and-turn-cancel/ideas/000-Live-E2E-Tool-Heartbeat-And-Turn-Cancel.md)
- プロセス追跡: session Close で ProcessManager を追跡集合から外す。`Stop` は `sync.Once` で冪等
