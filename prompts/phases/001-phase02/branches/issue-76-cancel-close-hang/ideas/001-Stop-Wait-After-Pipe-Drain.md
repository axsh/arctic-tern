# 001: Stop 打ち切り後も pipe 読み切り前に Wait しない

> **関連 Issue**: [axsh/arctic-tern#76](https://github.com/axsh/arctic-tern/issues/76)
>
> **先行仕様**: `prompts/phases/001-phase02/branches/issue-76-cancel-close-hang/ideas/000-Issue-76-Cancel-Close-Hang.md`
>
> **対象リポジトリ**: `axsh/arctic-tern`。cardbot R1–R7 は対象外。

## 背景 (Background)

仕様 000 の実装後、Claude / Codex の `ProcessManager` は `cmd.Wait()` を一度だけ所有し、stdout/stderr を読み切ってから Wait する、という契約を入れた。ところが `Stop` は、パイプ読み切り待ちが上限を超えると、読み切り未完了のまま `waitResult` を呼ぶ。

Go の `Cmd.StdoutPipe` は、`Wait` がプロセス終了後に pipe を閉じる。読み切り前に `Wait` すると、scanner は EOF ではなく `read |0: file already closed` を受ける。

再現手順の live Codex cancel では、1 回目は警告なしで成功し、2 回目は試験自体は PASS したが、次のログが出た。

1. `process stop wait timed out`（上限 5 秒）
2. `codex stdout scanner error` と `codex CLI stderr scanner error` の `file already closed`
3. その後の `codex exec resume` は完了した

計画 000 の総合判定は、成功した live ログにこの scanner エラーが出ていないことを根拠にしていた。2 回目の実行は、その前提が毎回は成り立たないことを示した。

現行の単体試験 `TestProcessManager_StdoutPipeReadableAfterProcessExit` は、試験側が EOF まで読んでから Wait する。`Stop` が上限超過後に Wait する経路は通らない。そのため、この失敗は自動試験で固定されていない。

原因の詳細は、ループ1の調査結果として次のとおりである。

- Windows `Stop` は `taskkill` と context cancel のあと、`waitPipes(5s)` を待つ。
- 5 秒以内に `markPipesDone` が来ないと、Warn を出したうえで `waitResult` する。
- その `Wait` が pipe を閉じ、まだ Read 中の scanner が `file already closed` を出す。
- cancel 済み turn は session 書き込みを抑止し、resume は別プロセスなので、試験が PASS しても契約違反は残る。

なぜ Windows で 5 秒以内に stdout が EOF にならないかは、子孫プロセスの handle 保持などが候補だが、本仕様の必須修正はそこではない。必須なのは、読み切り前に `Wait` しないことである。

## 要件 (Requirements)

### 必須要件 (Must)

#### S1: `cmd.Wait()` は pipe 読み切り後にだけ始める

- Claude / Codex の `ProcessManager` は、`StdoutPipe` / `StderrPipe` を使う起動では、`pipesDone` が閉じるまで `cmd.Wait()` を開始してはならない。
- `Stop` の待ちが上限を超えても、この制約は変わらない。
- stdout ループが自分で `cmd.Wait()` を呼ばない既存契約は維持する。Wait の所有者は引き続き `ProcessManager` である。

#### S2: `Stop` は上限時間内に戻る

- `Stop` は、pipe 読み切りや `Wait` が終わらなくても、既存の猶予と強制終了後待ちの上限内に戻ること。
- 仕様 000 の T3、つまり Stop / Close が無限に戻らない契約は維持する。
- `Stop` の冪等性は維持する。

#### S3: 打ち切り後も、まだ読んでいない stdout を Wait が閉じてはならない

- `Stop` が pipe 待ち上限で戻った直後でも、呼び出し側が stdout pipe から読めること。
- その Read が `file already closed` になってはならない。
- pipe を読み切り、`markPipesDone` したあとで、単一の Wait がプロセスを回収できること。

#### S4: cancel 停止で scanner の pipe close エラーを新たな失敗理由にしない

- `Stop` または cancel のあと、scanner が `file already closed` を受けても、それを turn の `stdout read error` として session を壊す経路を残さない。
- S1 を満たせば、Wait 由来のこのエラーは出ないことが正である。scanner 側は、停止済み context ではこの Read エラーを EventError にしない。

#### S5: 仕様 000 の回帰を壊さない

- 仕様 000 の Wait 一本化、Close 上限、cancel / terminate 契約、live cancel resume は維持する。
- 既存 `TestProcessManager_StdoutPipeReadableAfterProcessExit` は残す。

### 任意要件 (Optional)

- `process stop wait timed out` は、pipe 待ち打ち切りと Wait 待ち打ち切りを区別できる文言にする。
- Windows で停止後 5 秒以内に stdout が EOF にならない OS 側条件の追加調査。本仕様の合格条件には含めない。

## 実現方針 (Implementation Approach)

### 方針

1. **Wait 開始条件を一本化する**  
   `ensureWait` / `waitResult` は、`pipesDone` がある ProcessManager では、pipe 読み切り前に `cmd.Wait()` を開始しない。読み切り前の `waitResult` は、上限付きなら未完了として戻し、上限なしなら pipe 完了を待ってから Wait する。

2. **Stop は戻ってよいが、Wait を先取りしない**  
   `Stop` は kill / SIGTERM のあと pipe 完了を上限付きで待つ。上限超過なら Warn を出して `Stop` を戻す。このとき `cmd.Wait()` は始めない。回収は、後から pipe を読み切った stdout ループの `waitResult` に任せる。

3. **読み切り後の回収は残す**  
   pipe が上限内に読み切れた通常経路では、現行どおり `Stop` が `waitResult` してよい。ただしその時点では `pipesDone` 済みなので、S1 に反しない。

4. **scanner の停止時 Read エラー**  
   stdout scanner が Read エラーを受けたとき、`procCtx` が既に cancel 済みなら EventError を送らない。Warn ログは残してよい。

5. **対象ファイル**  
   - `shared/libs/go/codingagent/claudecode/process.go`
   - `shared/libs/go/codingagent/codex/process.go`
   - 両パッケージの `process_wait_internal_test.go`

agentservice の Close 上限は、本仕様では変えない。

### 失敗ケースの作り方

実装前に、次の単体試験を書いて現行コードで失敗させる。

1. `StdoutPipe` 付きで長寿命プロセスを起動する。Windows は `ping -n 30 127.0.0.1`、Unix は `sleep 30`。
2. ProcessManager に `pipesDone` を持たせる。reader はまだ読まず、`markPipesDone` もしない。
3. `Stop` を呼び、10 秒以内に戻ることを確認する。
4. `Stop` 復帰後に stdout pipe を読む。
5. 現行コードでは、`waitPipes` の 5 秒打ち切り後に `Wait` が pipe を閉じるため、Read が `file already closed` で失敗する。これが再現確認である。
6. 修正後は、同じ Read が成功するか、少なくとも `file already closed` にならない。その後 reader が読み切り、`markPipesDone` し、`waitResult` できる。

この試験は Claude と Codex の両方に置く。live cancel は回帰確認に使い、失敗ケースの正は上記単体試験とする。live は間欠だからである。

## 検証シナリオ (Verification Scenarios)

ユーザー指示の確認順を、次の粒度で残す。

1. 現行コードのまま、S3 の単体試験を Claude / Codex で実行する。
2. 試験が失敗し、失敗理由が stdout Read の `file already closed`、またはそれと同等の pipe close であること、現行未修正が原因であることを確認する。
3. S1–S4 を実装する。
4. 同じ単体試験を再実行し、PASS することを確認する。
5. 仕様 000 の Wait / Stop / Close 試験、Close 上限試験、`./scripts/process/build.sh` を実行する。
6. live 回帰として `./scripts/process/integration_test.sh --specify "TestLive.*Cancel|Heartbeat"` を実行する。
7. live cancel 後の resume が完了すること。scanner の `file already closed` が出た場合は、試験 PASS だけで合格にしない。
8. 6 または 7 が仕様と違う場合は、修正を続けず調査へ戻る、のではなく、実装ループ内の修正対象として扱う。execute-all 完了後にまだ S1–S4 を満たさない場合は、調査から再開する。

## 受け入れ条件 (Acceptance Criteria)

1. 現行コードで、S3 の単体試験が Claude / Codex とも失敗する。
2. 修正後、同じ試験が両方 PASS する。
3. `Stop` は pipe 未完了でも 10 秒以内に戻る。
4. `Stop` 復帰直後の stdout Read が `file already closed` にならない。
5. pipe 読み切り後に Wait が完了する。
6. 仕様 000 の ProcessManager / Close 上限 / cancel 回帰が落ちない。
7. live Codex cancel resume が完了する。
8. cardbot R1–R7 は対象外のままである。

## テスト項目 (Testing for the Requirements)

手動確認だけの項目は置かない。先に失敗を確認してから実装する。

### 単体テスト

| 要件 | テスト |
| :--- | :--- |
| S1 / S3 / S4 の再現 | 新規 `TestProcessManager_StopDoesNotCloseStdoutBeforeDrain`。実装前に失敗すること |
| S2 | 同試験内で `Stop` が 10 秒以内に戻ること。既存 `TestProcessManager_StopAfterProcessExit` / `ConcurrentStop` |
| S5 | 既存 `TestProcessManager_StdoutPipeReadableAfterProcessExit`、session Close、agentservice Close 上限試験 |

実行例:

```bash
cd shared/libs/go
go test ./codingagent/claudecode/ ./codingagent/codex/ -count=1 -run 'TestProcessManager_StopDoesNotCloseStdoutBeforeDrain'
```

### ビルド・全体検証

1. ビルド＋単体テスト:

```bash
./scripts/process/build.sh
```

Linux では `./scripts/process/build.sh --skip-etc` とする。

2. live cancel 回帰:

```bash
./scripts/process/integration_test.sh --specify "TestLive.*Cancel|Heartbeat"
```

全カテゴリ一括の `integration_test.sh` は使わない。cancel HTTP の Close 上限は `tests/` ではなく agentservice 単体試験で見る。

## 参考

- 先行仕様: `prompts/phases/001-phase02/branches/issue-76-cancel-close-hang/ideas/000-Issue-76-Cancel-Close-Hang.md`
- 再現で差異が出た手順: ローカル `prompts/phases/001-phase02/branches/issue-76-cancel-close-hang/_runs/procedures/000-Cancel-Close-Hang.md`（リポジトリには含めない）
- Go 契約: `Cmd.StdoutPipe` は、読み切り前の `Wait` を誤りとする
