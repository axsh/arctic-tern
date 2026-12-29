# 000: Issue #78 — Bifrost SDK ログが Tern logger を迂回して stdout に出る

> **関連 Issue**: [axsh/arctic-tern#78](https://github.com/axsh/arctic-tern/issues/78)
>
> **対象リポジトリ**: `axsh/arctic-tern`

## 背景 (Background)

`llm_gateway` を有効にした埋め込みサーバで、`server.WithLogger(customLogger)` を渡しても、`server.Shutdown` のときに Bifrost SDK のログがプロセスの stdout へ直接書かれる。Issue #78 の観測では、Tern 自身のログは `customLogger` に届く一方、次の 2 行が stdout に混ざる。

```json
{"level":"info","time":"2026-12-29T15:58:23+09:00","message":"closing all request channels..."}
{"level":"info","time":"2026-12-29T15:58:23+09:00","message":"all request channels closed"}
```

渡した logger の出力先、レベル、形式は、これらの行には適用されない。stdout に JSON など機械可読な結果を出す埋め込みアプリでは、結果全体を 1 つの JSON として parse できなくなる。

観測環境（Issue 記載）:

| 項目 | 値 |
| :--- | :--- |
| arctic-tern | v0.2.18 |
| Bifrost | `github.com/maximhq/bifrost/core` v1.7.7（本リポジトリでは `github.com/axsh/bifrost/core` へ replace） |
| Go / OS | 1.27.4, windows/amd64 |
| 再現操作 | `codex` / `openai` / `gpt-5.3-codex` / `mode: responses` で gateway 経由の呼び出し後に `server.Shutdown` |

現行 `main`（`2e1f8a6`）でも、原因箇所は未修正である。

```go
func initBifrostSDK(account *BifrostAccount, log logger.Logger) (*bifrost.Bifrost, error) {
	bifrostCfg := bifrostSchemas.BifrostConfig{
		Account:         account,
		Logger:          nil, // use Bifrost default logger
		InitialPoolSize: 10,
	}
```

`Logger` が `nil` のとき、`bifrost.Init` は `NewDefaultLogger(schemas.LogLevelInfo)` に落ちる。Bifrost の `DefaultLogger` は Info / Debug を stdout の zerolog JSON で書く。`initBifrostSDK` は `NewBifrostDriver` と `ReloadProfiles` の両方から呼ばれる。

`NewBifrostDriver` は `log == nil` のとき既に `logger.NewDefault(logger.LevelInfo)` へ置き換える。`ReloadProfiles` は `d.logger`（`WithComponent("bifrost-driver")` 済み）を渡す。`initBifrostSDK` 自身は現状 `log` を使っていない。

### 本仕様で決めること

| 項目 | 決定 |
| :--- | :--- |
| 修正箇所 | `initBifrostSDK` で Bifrost に Tern logger の adapter を渡す。初回初期化と `ReloadProfiles` の再初期化を同じ経路で直す |
| adapter | `schemas.Logger` を実装し、記録を Tern の `logger.Logger` へ転送する |
| レベル対応 | Bifrost `Debug` → Tern `Debug`、Bifrost `Info` → Tern `Debug`、`Warn` → `Warn`、`Error` → `Error`、`Fatal` → Tern `Error` |
| Fatal | プロセスを終了しない。埋め込み側のプロセスを Bifrost の Fatal で落とさない |
| 出力制御 | `SetLevel` / `SetOutputType` は無視する。レベル・形式・出力先は Tern logger が持つ |
| nil | `initBifrostSDK` に `nil` logger が来ても panic しない。Tern の default logger を使う。Bifrost default logger には戻さない |
| スコープ外 | Bifrost SDK 本体の改修、gateway HTTP アクセスログの新設、ログ設定 YAML のスキーマ変更 |

Bifrost `Info` を Tern `Debug` に落とす理由は二つある。Issue が観測した停止行は Bifrost の routine な内部 Info であること。Tern のログ規範では Info を運用者向けの起動・終了に限ること。転送自体は行い、Tern logger のレベルが Debug なら記録は残る。

---

## 要件 (Requirements)

### 必須要件

1. `server.WithLogger` で渡した logger を使うサーバを起動・停止したとき、Bifrost SDK のログが stdout に直接書かれない。
2. Bifrost のログは、渡した Tern logger へ転送される。レベルを下げた場合は、写像後のレベルが有効なときに記録される。
3. `ReloadProfiles` で Bifrost を再初期化したあとも、同じ Tern logger（同じ adapter 方針）が使われる。
4. `log` が `nil` でも panic しない。
5. Bifrost `Fatal` は Tern `Error` として記録し、`os.Exit` しない。
6. adapter は `schemas.Logger` の全メソッドを実装する。`LogHTTPRequest` の `Send` も Tern logger へ届く。
7. 既存の Bifrost driver 初期化・Launch / Shutdown・ReloadProfiles の振る舞いは回帰しない。

### 任意要件

- adapter に `component=bifrost` を付け、Tern 本体の `bifrost-driver` ログと区別できるようにする。
- Bifrost の format 引数（`Msgf` 相当の `args ...any`）を、人が読める 1 メッセージに整形して転送する。

### 受け入れ条件（Issue #78）

- [ ] カスタム logger 付きでサーバを起動・停止しても、Bifrost ログが stdout に出ない。
- [ ] Bifrost ログが、渡した logger へ転送される（下げた場合は写像後レベルが有効なとき）。
- [ ] `ReloadProfiles` で Bifrost を再初期化したあとも、同じ logger が使われる。
- [ ] `nil` の `log` で panic しない。

---

## 実現方針 (Implementation Approach)

### adapter

`shared/libs/go/llmgateway` に、Bifrost `schemas.Logger` を実装する型を置く。保持するのは Tern の `logger.Logger` だけとする。

```go
type bifrostLoggerAdapter struct {
	log logger.Logger
}

func newBifrostLoggerAdapter(log logger.Logger) bifrostSchemas.Logger
```

`newBifrostLoggerAdapter` は `log == nil` なら `logger.NewDefault(logger.LevelInfo)` を使い、続けて `WithComponent("bifrost")` する。

メソッドの転送:

| Bifrost | Tern | 備考 |
| :--- | :--- | :--- |
| `Debug(msg, args...)` | `Debug` | `args` があれば `fmt.Sprintf` で本文を作る。`%` が無く整形できないときは本文のあとに args を付ける |
| `Info(msg, args...)` | `Debug` | 上記と同じ整形。routine な SDK Info を運用 Info にしない |
| `Warn(msg, args...)` | `Warn` | |
| `Error(msg, args...)` | `Error` | |
| `Fatal(msg, args...)` | `Error` | 終了しない |
| `SetLevel` | no-op | Tern logger のレベルを正とする |
| `SetOutputType` | no-op | Tern logger の format / writer を正とする |
| `LogHTTPRequest(level, msg)` | builder | `Str` / `Int` / `Int64` を溜め、`Send` で写像後レベルへ 1 行出す |

`initBifrostSDK` は次のようにする。

```go
bifrostCfg := bifrostSchemas.BifrostConfig{
	Account:         account,
	Logger:          newBifrostLoggerAdapter(log),
	InitialPoolSize: 10,
}
```

`NewBifrostDriver` からの呼び出しは、既存どおり nil を default logger に置き換えた `log` を渡す。`ReloadProfiles` は `d.logger` を渡す。どちらも adapter 経由になる。

### 変更対象

| ファイル | 変更 |
| :--- | :--- |
| `shared/libs/go/llmgateway/bifrost_logger.go` | adapter 本体（新規） |
| `shared/libs/go/llmgateway/bifrost_logger_test.go` | レベル写像、Fatal 非終了、nil、HTTP builder（新規） |
| `shared/libs/go/llmgateway/bifrost_driver.go` | `initBifrostSDK` が adapter を渡す |
| `shared/libs/go/llmgateway/bifrost_driver_test.go` | Shutdown 時に custom logger へ転送され、Reload 後も同じ方針であること |
| `tests/` の統合テスト | `server.WithLogger` + Launch / Shutdown で stdout に Bifrost JSON 行が出ないこと |
| `docs/use-cases.md` | 埋め込み時、`WithLogger` を渡すと Bifrost SDK ログもその logger に乗り、stdout を汚さないこと |
| `docs/examples.md` | `server.WithLogger` の短い例 |
| `docs/architecture.md` | LLM gateway が Bifrost SDK ログを Tern logger に集約すること |

`docs/reference-manual-web-apis.md` は HTTP 契約の文書であり、本件の logger 注入は対象外とする。

---

## 検証シナリオ (Verification Scenarios)

Issue #78 の再現手順を、修正後の完了イメージとして残す。

1. `llm_gateway` を有効にし、`server.New(server.WithConfigPath(path), server.WithLogger(customLogger))` でサーバを作る。
2. `server.Launch` で起動する。
3. セッションを作り、LLM gateway 経由でモデルを呼ぶ。Issue の観測構成は `codex`、`openai`、`gpt-5.3-codex`、`mode: responses`。モデル呼び出しができない環境では、Bifrost SDK が初期化される Launch / Shutdown を正とする。
4. `server.Shutdown` で停止する。
5. Tern 自身のログは `customLogger` に届く。
6. stdout には、`closing all request channels...` および `all request channels closed` の Bifrost JSON 行が出ない。
7. `customLogger` のレベルが Debug なら、それらの停止メッセージ（または同等の Bifrost 停止ログ）が logger 側に残る。レベルが Info なら、写像後 Debug なので Info logger には出なくてよい。
8. `ReloadProfiles` のあとにもう一度 Shutdown しても、stdout に Bifrost JSON 行が出ず、同じ logger 方針が続く。
9. `NewBifrostDriver(..., nil)` および `initBifrostSDK(account, nil)` が panic しない。

---

## テスト項目 (Testing for the Requirements)

手動確認だけの計画は置かない。

### 単体テスト

| 要件 | テスト |
| :--- | :--- |
| 1, 2 | adapter が Debug / Info / Warn / Error / Fatal を Tern logger へ写像すること。Info は Debug として届くこと |
| 2 | capture logger を渡した `BifrostDriver` の Shutdown で、Bifrost 停止メッセージが logger に残り得ること（SDK がその行を出す場合） |
| 3 | `ReloadProfiles` 後の Shutdown でも stdout に Bifrost default JSON が出ないこと |
| 4 | `newBifrostLoggerAdapter(nil)` と `initBifrostSDK(account, nil)` が panic しないこと |
| 5 | `Fatal` 呼び出し後もテストプロセスが継続すること |
| 6 | `LogHTTPRequest` の `Send` が logger に届くこと |
| 7 | 既存 `TestBifrostDriver_New` / `LaunchShutdown` / `BifrostSDK_Init` / `BifrostSDK_ReloadProfiles` |

stdout の直接書き込みは、テスト内で `os.Stdout` をパイプへ差し替えて捕まえる。Bifrost default logger の JSON（`"message":"closing all request channels..."`）がパイプに出たら失敗とする。

### 統合テスト

`tests/` に、`llm_gateway` を有効にした `server.New` + `WithLogger` + `Launch` + `Shutdown` を置き、プロセス stdout に Bifrost の停止 JSON が出ないこと、および Debug の capture logger に転送され得ることを確認する。live なモデル呼び出しは必須にしない。Issue 手順 3 は、vault と CLI があるときの追加確認とする。

### ビルド・全体検証

1. ビルド＋単体テスト:

```bash
./scripts/process/build.sh
```

2. gateway / logger 関連の統合テスト:

```bash
./scripts/process/integration_test.sh --specify "TestBifrost|TestLLMGateway.*Logger|BifrostSDK"
```

3. 既存 LLM gateway 回帰:

```bash
./scripts/process/integration_test.sh --specify "TestLLMGateway"
```

全件の `integration_test.sh` は、本仕様の開発中検証には使わない。live Codex 試験は、本件の logger 修正の必須ゲートにしない。

---

## ドキュメント

実装後、次を現行コードと揃える。

- `docs/use-cases.md`: 埋め込みと `server.WithLogger` の関係
- `docs/examples.md`: logger 注入の短い例
- `docs/architecture.md`: gateway ログの集約

リリース前に、上記に加え `docs/` と README 索引の記述が本変更および既存の公開契約と食い違っていないかを確認する。

---

## 参考

- Issue: [axsh/arctic-tern#78](https://github.com/axsh/arctic-tern/issues/78)
- 現行初期化: `shared/libs/go/llmgateway/bifrost_driver.go` の `initBifrostSDK`
- logger 契約: `shared/libs/go/logger/logger.go`、`server.WithLogger`
