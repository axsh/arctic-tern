# 000-Issue-78-Bifrost-SDK-Stdout-Logs

> **Source Specification**: [000-Issue-78-Bifrost-SDK-Stdout-Logs.md](../ideas/000-Issue-78-Bifrost-SDK-Stdout-Logs.md)
>
> **Related Issue**: [#78](https://github.com/axsh/arctic-tern/issues/78)

## Goal Description

Issue #78 を直す。`initBifrostSDK` が Bifrost に `Logger: nil` を渡しているため、SDK の default logger が Info を stdout の JSON で書く。Tern の `logger.Logger` を `schemas.Logger` へ橋渡しする adapter を入れ、初回初期化と `ReloadProfiles` の再初期化の両方で同じ logger 方針を使う。カスタム logger 付きの起動・停止で、Bifrost の停止ログが stdout に出ないようにする。

## User Review Required

None.

## Requirement Traceability

| Requirement (from Spec) | Implementation Point (Section/File) |
| :--- | :--- |
| 必須 1 カスタム logger 付き起動・停止で Bifrost ログが stdout に出ない | Proposed Changes > `bifrost_driver.go` `initBifrostSDK`。テスト `TestBifrostDriver_ShutdownDoesNotWriteBifrostJSONToStdout` / `TestLLMGateway_BifrostLoggerKeepsLogsOffStdout` |
| 必須 2 Bifrost ログを渡した logger へ転送。下げたレベルは写像後が有効なとき記録 | Proposed Changes > `bifrost_logger.go`。テスト `TestBifrostLoggerAdapter_MapsLevels` / `TestBifrostDriver_ShutdownForwardsLogsWhenDebugEnabled` |
| 必須 3 `ReloadProfiles` 後も同じ logger 方針 | Proposed Changes > `ReloadProfiles` は既存どおり `initBifrostSDK` を呼ぶ。テスト `TestBifrostDriver_ReloadProfilesKeepsLoggerOffStdout` |
| 必須 4 `log` が nil でも panic しない | Proposed Changes > `newBifrostLoggerAdapter`。テスト `TestBifrostLoggerAdapter_NilLogDoesNotPanic` / `TestInitBifrostSDK_NilLogDoesNotPanic` |
| 必須 5 Fatal は Error として記録し `os.Exit` しない | Proposed Changes > adapter `Fatal`。テスト `TestBifrostLoggerAdapter_FatalDoesNotExit` |
| 必須 6 `schemas.Logger` 全メソッド。`LogHTTPRequest.Send` も届く | Proposed Changes > adapter 全メソッド。テスト `TestBifrostLoggerAdapter_LogHTTPRequest` / `SetLevelAndSetOutputTypeAreNoop` |
| 必須 7 既存 driver 初期化・Launch/Shutdown・Reload の回帰 | 既存 `TestBifrostDriver_New` / `LaunchShutdown` / `BifrostSDK_Init` / `BifrostSDK_ReloadProfiles` |
| 任意 component=`bifrost` | `newBifrostLoggerAdapter` が `WithComponent("bifrost")` |
| 任意 format 引数の整形 | `formatBifrostMessage` |
| 受け入れ 4 項目 | 上記必須 1–4 と同じテスト |
| 検証シナリオ 1–9 | 統合テストと driver テスト。live モデル呼び出しは必須にしない |
| ドキュメント | `docs/use-cases.md` / `docs/examples.md` / `docs/architecture.md` |

## Proposed Changes

計画の記述順は、各コンポーネントで `_test.go` を先に置く。

### 1. Bifrost logger adapter

#### [NEW] [shared/libs/go/llmgateway/bifrost_logger_test.go](shared/libs/go/llmgateway/bifrost_logger_test.go)

*   **Description**: adapter のレッドテストを先に書く。実装前は型が無いのでコンパイル失敗、または未実装で失敗する。失敗理由が「機能がまだ無い」ことであることを確認してから実装する。
*   **Technical Design**: capture logger をテスト内に置く。

```go
type captureLogger struct {
	mu      sync.Mutex
	entries []captureEntry
}

type captureEntry struct {
	level  string
	msg    string
	fields []any
}

func (l *captureLogger) Trace(msg string, fields ...any) { l.append("trace", msg, fields) }
func (l *captureLogger) Debug(msg string, fields ...any) { l.append("debug", msg, fields) }
func (l *captureLogger) Info(msg string, fields ...any)  { l.append("info", msg, fields) }
func (l *captureLogger) Warn(msg string, fields ...any)  { l.append("warn", msg, fields) }
func (l *captureLogger) Error(msg string, fields ...any) { l.append("error", msg, fields) }
func (l *captureLogger) WithFields(map[string]any) logger.Logger { return l }
func (l *captureLogger) WithComponent(string) logger.Logger      { return l }
```

*   **Logic**:
    *   `TestBifrostLoggerAdapter_MapsLevels`: Debug→debug、Info→debug、Warn→warn、Error→error。Info が Tern Info に届いたら失敗。
    *   `TestBifrostLoggerAdapter_FormatsArgs`: `Debug("n=%d", 3)` が `n=3` になる。
    *   `TestBifrostLoggerAdapter_FatalDoesNotExit`: `Fatal("boom")` のあとテストが続き、error として記録される。
    *   `TestBifrostLoggerAdapter_NilLogDoesNotPanic`: `newBifrostLoggerAdapter(nil).Info("x")` が panic しない。
    *   `TestBifrostLoggerAdapter_LogHTTPRequest`: `LogHTTPRequest(LogLevelInfo, "GET /v1").Str("path","/v1").Int("status",200).Send()` が Debug として届く。
    *   `TestBifrostLoggerAdapter_SetLevelAndSetOutputTypeAreNoop`: 呼んでも panic せず、続く Debug が logger に届く。

#### [NEW] [shared/libs/go/llmgateway/bifrost_logger.go](shared/libs/go/llmgateway/bifrost_logger.go)

*   **Description**: Bifrost `schemas.Logger` を実装し、Tern logger へ転送する。
*   **Technical Design**:

```go
type bifrostLoggerAdapter struct {
	log logger.Logger
}

func newBifrostLoggerAdapter(log logger.Logger) bifrostSchemas.Logger {
	if log == nil {
		log = logger.NewDefault(logger.LevelInfo)
	}
	return &bifrostLoggerAdapter{log: log.WithComponent("bifrost")}
}

func formatBifrostMessage(msg string, args []any) string {
	if len(args) == 0 {
		return msg
	}
	if strings.Contains(msg, "%") {
		return fmt.Sprintf(msg, args...)
	}
	return strings.TrimSpace(msg + " " + fmt.Sprint(args...))
}

func (a *bifrostLoggerAdapter) Debug(msg string, args ...any) {
	a.log.Debug(formatBifrostMessage(msg, args))
}
func (a *bifrostLoggerAdapter) Info(msg string, args ...any) {
	a.log.Debug(formatBifrostMessage(msg, args))
}
func (a *bifrostLoggerAdapter) Warn(msg string, args ...any) {
	a.log.Warn(formatBifrostMessage(msg, args))
}
func (a *bifrostLoggerAdapter) Error(msg string, args ...any) {
	a.log.Error(formatBifrostMessage(msg, args))
}
func (a *bifrostLoggerAdapter) Fatal(msg string, args ...any) {
	a.log.Error(formatBifrostMessage(msg, args))
}
func (a *bifrostLoggerAdapter) SetLevel(bifrostSchemas.LogLevel)             {}
func (a *bifrostLoggerAdapter) SetOutputType(bifrostSchemas.LoggerOutputType) {}
func (a *bifrostLoggerAdapter) LogHTTPRequest(level bifrostSchemas.LogLevel, msg string) bifrostSchemas.LogEventBuilder {
	return &bifrostLogEvent{adapter: a, level: level, msg: msg}
}
```

*   **Logic**:
    *   HTTP builder は `Str` / `Int` / `Int64` を fields に溜め、`Send` で写像する。`LogLevelDebug` と `LogLevelInfo` は Tern Debug、`LogLevelWarn` は Warn、`LogLevelError` は Error、それ以外は Debug。
    *   `fmt.Sprintf` が panic し得る場合は recover して `msg + " " + fmt.Sprint(args...)` に落とす。埋め込みプロセスをログ整形で落とさない。
    *   コンパイル時に `var _ bifrostSchemas.Logger = (*bifrostLoggerAdapter)(nil)` を置く。

HTTP builder:

```go
type bifrostLogEvent struct {
	adapter *bifrostLoggerAdapter
	level   bifrostSchemas.LogLevel
	msg     string
	fields  []any
}

func (e *bifrostLogEvent) Str(key, val string) bifrostSchemas.LogEventBuilder {
	e.fields = append(e.fields, key, val)
	return e
}
func (e *bifrostLogEvent) Int(key string, val int) bifrostSchemas.LogEventBuilder {
	e.fields = append(e.fields, key, val)
	return e
}
func (e *bifrostLogEvent) Int64(key string, val int64) bifrostSchemas.LogEventBuilder {
	e.fields = append(e.fields, key, val)
	return e
}
func (e *bifrostLogEvent) Send() {
	switch e.level {
	case bifrostSchemas.LogLevelWarn:
		e.adapter.log.Warn(e.msg, e.fields...)
	case bifrostSchemas.LogLevelError:
		e.adapter.log.Error(e.msg, e.fields...)
	default:
		e.adapter.log.Debug(e.msg, e.fields...)
	}
}
```

### 2. Driver 初期化

#### [MODIFY] [shared/libs/go/llmgateway/bifrost_driver_test.go](shared/libs/go/llmgateway/bifrost_driver_test.go)

*   **Description**: Shutdown / Reload / nil のレッドテストを追加する。
*   **Technical Design**: stdout 差し替えヘルパー。

```go
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	old := os.Stdout
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	_ = r.Close()
	return buf.String()
}

func bifrostShutdownJSONOnStdout(s string) bool {
	return strings.Contains(s, `"message":"closing all request channels..."`) ||
		strings.Contains(s, `"message":"all request channels closed"`)
}
```

*   **Logic**:
    *   `TestBifrostDriver_ShutdownDoesNotWriteBifrostJSONToStdout`: stdout を差し替えた状態で `NewBifrostDriver(..., captureLogger)` → `Launch` → `Shutdown`。Bifrost default JSON が出たら失敗。
    *   `TestBifrostDriver_ShutdownForwardsLogsWhenDebugEnabled`: capture logger に、停止メッセージが Debug として残るか、少なくとも Bifrost JSON が stdout に無いこと。SDK が停止行を出さない場合は stdout 側を正とし、logger 転送は adapter 単体テストで保証する。停止行が出た場合は logger 側にも同じ本文があること。
    *   `TestBifrostDriver_ReloadProfilesKeepsLoggerOffStdout`: Reload 後に再度 Launch 相当の Shutdown 経路を通し、stdout に JSON が出ない。既存 Reload テストは SDK インスタンス差し替えを維持する。
    *   `TestInitBifrostSDK_NilLogDoesNotPanic`: `initBifrostSDK(account, nil)` が error でも panic でもなく、成功時は Shutdown できる。
    *   既存 `TestBifrostDriver_*` は変更せず回帰として残す。

#### [MODIFY] [shared/libs/go/llmgateway/bifrost_driver.go](shared/libs/go/llmgateway/bifrost_driver.go)

*   **Description**: `initBifrostSDK` が adapter を Bifrost に渡す。`log` 引数を実際に使う。
*   **Technical Design**:

```go
func initBifrostSDK(account *BifrostAccount, log logger.Logger) (*bifrost.Bifrost, error) {
	bifrostCfg := bifrostSchemas.BifrostConfig{
		Account:         account,
		Logger:          newBifrostLoggerAdapter(log),
		InitialPoolSize: 10, // small pool — tern has low concurrency
	}
	bi, err := bifrost.Init(context.Background(), bifrostCfg)
	if err != nil {
		return nil, fmt.Errorf("bifrost SDK init: %w", err)
	}
	return bi, nil
}
```

*   **Logic**:
    *   `NewBifrostDriver` は既存どおり nil log を default に置き換えてから `initBifrostSDK(d.account, log)` を呼ぶ。
    *   `ReloadProfiles` は既存どおり `initBifrostSDK(d.account, d.logger)` を呼ぶ。adapter が毎回作られるが、転送先は同じ driver logger 方針である。
    *   `Logger: nil` のコメントは削除する。

### 3. 統合テスト

#### [NEW] [tests/llm_gateway_bifrost_logger_test.go](tests/llm_gateway_bifrost_logger_test.go)

*   **Description**: Issue 手順 1, 2, 4, 5, 6 を、live モデル呼び出しなしで再現する。手順 3 は vault / CLI があるときの追加確認とし、必須にしない。
*   **Technical Design**: `tests/llm_gateway_error_log_test.go` の一時 config（`llm_gateway` + `model_profiles_path`）を流用する。`server.New(WithConfigPath, WithLogger(captureLogger))` → `Launch` → `Shutdown`。stdout パイプで Bifrost JSON を探す。
*   **Logic**:
    *   テスト名は `TestLLMGateway_BifrostLoggerKeepsLogsOffStdout`。`--specify "TestBifrost|TestLLMGateway.*Logger|BifrostSDK"` に掛かるようにする。
    *   capture logger に Tern 自身の起動・停止ログが届くこと。
    *   Debug capture なら、SDK が停止行を出した場合にその本文が logger 側にあること。出ない場合は stdout 非汚染を正とする。
    *   live 呼び出しは行わない。

### 4. ドキュメント

#### [MODIFY] [docs/use-cases.md](docs/use-cases.md)

*   埋め込み節に、`server.WithLogger` を渡すと Bifrost SDK のログもその logger に乗り、stdout を直接汚さないことを書く。

#### [MODIFY] [docs/examples.md](docs/examples.md)

*   Server 例の近くに、`server.WithLogger(customLogger)` の短い例を足す。

#### [MODIFY] [docs/architecture.md](docs/architecture.md)

*   LLMGP 節に、gateway が Bifrost SDK ログを Tern logger に集約することを書く。

## Step-by-Step Implementation Guide

1. [x] **Adapter tests (FAIL first)**: `bifrost_logger_test.go` を追加する。型が無い、または写像が未実装で失敗することを確認する。失敗理由をレッド記録に書く。
2. [x] **Adapter implement**: `bifrost_logger.go` を追加し、手順 1 のテストを通す。
3. [x] **Driver tests (FAIL first)**: `bifrost_driver_test.go` に stdout / Reload / nil テストを足す。現行 `Logger: nil` のため、Shutdown で Bifrost JSON が stdout に出て失敗することを確認する。
4. [x] **Driver implement**: `initBifrostSDK` が `newBifrostLoggerAdapter(log)` を渡す。
5. [x] **Driver tests PASS**: 手順 3 と既存 driver テストが通る。
6. [x] **Integration test**: `tests/llm_gateway_bifrost_logger_test.go` を追加し、実装後に通ることを確認する。実装前に足した場合は stdout 汚染で失敗することを確認する。
7. [x] **Docs**: use-cases / examples / architecture を更新する。
8. [x] **Verify**: Verification Plan の build と selective integration を実行する。
9. [x] **総合判定**: 全テスト成功後、本計画末尾に総合判定結果を書く。
10. [/] **Commit / far-knowledge / push**: 意味単位で commit する。全成功後に record-far-knowledge を行い、`git push` する。

## Verification Plan

### Automated Verification

Windows（本環境）:

1. **Build & Unit Tests**:

```bash
./scripts/process/build.sh
```

2. **Integration（logger / Bifrost）**:

```bash
./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestBifrost|TestLLMGateway.*Logger|BifrostSDK"
```

3. **Integration（既存 LLM gateway 回帰）**:

```bash
./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestLLMGateway"
```

> 注: 現行 `integration_test.sh` は `--categories` を持たないため、`--specify` のみを使う。全件実行はしない。live Codex 試験は本件の必須ゲートにしない。

*   **Log Verification**: 統合テストの capture logger に Tern の起動・停止が届くこと。stdout 採取に `"message":"closing all request channels..."` が無いこと。

### E2E Tests

本件は埋め込みサーバの logger 注入と Shutdown 時 stdout の契約である。画面 GUI は無い。`tests/llm_gateway_bifrost_logger_test.go` が `server.New` / `Launch` / `Shutdown` を通す結合試験であり、別の画面 E2E は不要。

#### [NEW] [tests/llm_gateway_bifrost_logger_test.go](tests/llm_gateway_bifrost_logger_test.go)

*   **テストケース**: `TestLLMGateway_BifrostLoggerKeepsLogsOffStdout`
*   **検証ポイント**: カスタム logger 付き Launch / Shutdown のあと、stdout に Bifrost default JSON が無く、Tern ログは capture logger に届く

### テスト項目設計（ボトムアップ）とセルフレビュー

| 順序 | 層 | テスト |
| :--- | :--- | :--- |
| 1 | C: adapter 写像 | `TestBifrostLoggerAdapter_*` |
| 2 | B: driver Init / Shutdown / Reload | `TestBifrostDriver_Shutdown*` / `ReloadProfilesKeepsLoggerOffStdout` / `TestInitBifrostSDK_NilLogDoesNotPanic` |
| 3 | A: 埋め込み server | `TestLLMGateway_BifrostLoggerKeepsLogsOffStdout` |
| 回帰 | 既存 driver | `TestBifrostDriver_New` ほか |

観点チェックリスト (§8.3): 1 正常系（写像と Shutdown）✅、2 異常・境界（nil、Fatal、Sprintf）✅、3 外部連携（実 Bifrost Init / Shutdown）✅、4 データ一貫性 N/A、5 状態遷移（Reload 後の再 Init）✅、6 設定（WithLogger）✅、7 副作用（stdout 汚染なし、Fatal で落ちない）✅。

**セルフレビュー (§8.4)**:

1. **網羅性**: adapter、driver、埋め込み server、Reload、nil を積めば、必須 1–7 と Issue 受け入れ 4 項目を言い切れる。live モデル呼び出しは仕様どおり必須にしない。
2. **証拠**: レベル名と本文、stdout の JSON 不在、Reload 後の再確認まで見る。
3. **迂回排除**: stdout パイプで Bifrost default JSON を直接探し、adapter を通さず default logger が残っていないことを見る。
4. **依存**: adapter → driver → server の順で積み上げる。

### 総合判定プロセス

全テスト成功後、testing-rules の総合判定に従い、本計画書末尾へ「総合判定結果」を追記する。

## Documentation

#### [MODIFY] [docs/use-cases.md](docs/use-cases.md)

*   **更新内容**: 埋め込み時の `server.WithLogger` と Bifrost ログの集約。

#### [MODIFY] [docs/examples.md](docs/examples.md)

*   **更新内容**: `server.WithLogger` の短い例。

#### [MODIFY] [docs/architecture.md](docs/architecture.md)

*   **更新内容**: gateway が Bifrost SDK ログを Tern logger に集約すること。

## レッド記録

| 試験 | 結果 | 落ちた理由 |
| :--- | :--- | :--- |
| `TestBifrostLoggerAdapter_*` | FAIL（build failed） | `undefined: newBifrostLoggerAdapter`。adapter がまだ無い。環境不調ではない |
| `TestBifrostDriver_ShutdownDoesNotWriteBifrostJSONToStdout` | FAIL | stdout に `closing all request channels...` / `all request channels closed` の Bifrost JSON が出た。`Logger: nil` のため |
| `TestBifrostDriver_ShutdownForwardsLogsWhenDebugEnabled` | FAIL | 同上 |
| `TestBifrostDriver_ReloadProfilesKeepsLoggerOffStdout` | FAIL | Reload の Shutdown でも同じ JSON が stdout に出た |
| `TestInitBifrostSDK_NilLogDoesNotPanic` | PASS（修正前） | 修正前は `log` 未使用のため panic しない。修正後は stdout 非汚染も見る |

## 総合判定結果

**判定**: ⚠️ 条件付き確認完了

#### テスト結果サマリ
- 全テスト数: build 単体 1717 件成功 + 指定統合。`--specify "TestBifrost|TestLLMGateway.*Logger|BifrostSDK"` は 1 件。gateway 回帰は live 1 件を除き成功
- 成功: build 1717 件、logger 統合 1 件、gateway 回帰（3100 を使わない試験）
- 失敗: 0 件（最終再実行）
- 事実上スキップ: build の既存 SKIP 3 件。`TestLLMGateway_Responses_AdditionalTools_LiveOpenAI` は本環境で port 3100 が無関係な `qvc.exe` に占有されており未実行

#### チェック項目の結果
| # | チェック項目 | 結果 | 備考 |
|---|------------|------|------|
| 1 | スキップされたテスト | ⚠️ | `TestBifrostClient_GenerateMessage_Integration` など既存 SKIP 3 件。本件の新規試験は SKIP していない |
| 2 | 部分的なエラー | ✅ | 対象試験は PASS。修正後の Shutdown で Bifrost JSON は stdout に出ていない |
| 3 | 迂回処理による偽成功 | ✅ | stdout パイプで Bifrost default JSON を直接探し、capture logger への Debug 転送も確認した |
| 4 | アダプタ・コンフィグの誤適用 | ✅ | `initBifrostSDK` が adapter を渡し、`ReloadProfiles` 後も同じ経路を通る |
| 5 | テスト間の依存・順序問題 | ✅ | adapter、driver、埋め込み server を個別にも実行して成功した |
| 6 | カバレッジの妥当性 | ⚠️ | 必須要件の単体・結合は揃っている。live モデル呼び出しは仕様どおり必須ではない。port 3100 衝突で LiveOpenAI は未実行 |
| 7 | 外部システムの状態 | ⚠️ | Git Bash / Windows。port 3100 は `C:\Users\yamya\myprog\quevico\bin\qvc.exe` が LISTEN していた。初回 build の `TestHandleSendMessage_CodexRetryableProcessRetriesSameResume` は再実行で成功した一過性失敗 |

#### 判定理由
Issue 78 の受け入れ条件は、adapter 単体、driver の Shutdown / Reload / nil、埋め込み server の結合試験で確認した。条件付きにした理由は、build の既存 SKIP、3100 占有による live 試験未実行、初回 build の一過性失敗である。
