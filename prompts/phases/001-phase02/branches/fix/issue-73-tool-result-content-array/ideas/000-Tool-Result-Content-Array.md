# 000: Anthropic gateway — `tool_result.content` 配列形式の変換対応

> **関連 Issue**: [axsh/arctic-tern#73](https://github.com/axsh/arctic-tern/issues/73)
>
> **調査メモ**: ブランチ切替後の調査で、失敗点は `ContentBlock.Content` の `string` 固定と、文字列専用の Bifrost マッピングであることを確認した。
>
> **関連 PR（参考・未マージ）**: [axsh/arctic-tern#68](https://github.com/axsh/arctic-tern/pull/68) の `2a0a177` は配列を text 結合して文字列化するのみで、image を保持しない。本仕様では採用しない。

## 背景 (Background)

LLM Gateway の Anthropic Messages 互換エンドポイント（`POST /v1/messages`）は、リクエストを Bifrost 形式へ変換してからプロバイダへ送る。変換層は `shared/libs/go/llmgateway/anthropic` にある。

Anthropic Messages API では、`tool_result` ブロックの `content` は次のいずれかである。

- 文字列
- content block の配列（`text` / `image` / `document` など）

現状の型定義は次のとおり `Content` が `string` 固定である。

```go
// shared/libs/go/llmgateway/anthropic/types.go
type ContentBlock struct {
    // ...
    ToolUseID string `json:"tool_use_id,omitempty"`
    Content   string `json:"content,omitempty"`
    Source    *ImageSource `json:"source,omitempty"`
}
```

そのため、コーディングエージェントが画像ファイルを読んだあとに会話を再開するといった、履歴に

```json
{
  "type": "tool_result",
  "tool_use_id": "toolu_example",
  "content": [
    {
      "type": "image",
      "source": {
        "type": "base64",
        "media_type": "image/png",
        "data": "<base64>"
      }
    }
  ]
}
```

を含むリクエストが来ると、`convertMessage` が `[]ContentBlock` への Unmarshal に失敗する。ハンドラはこれを `conversion_error` として HTTP 500 で返す。ゲートウェイプロセス自体は健全でも、当該履歴を含む以降の `/v1/messages` はすべて失敗する。

トップレベル message content の `type: "image"` は既に Bifrost `input_image` へ変換できる（コミット `54ba2d2`）。しかし `tool_result.content` 内の image は、パース失敗によりその経路に到達しない。パースだけ直し文字列へ flatten しても、画像の意味は失われる。

Bifrost（依存の axsh fork）は既に次を持つ。

- `ResponsesToolCallOutputStr`（文字列出力）
- `ResponsesFunctionToolCallOutputBlocks`（text / image 等のブロック配列）

ゲートウェイ側の型と変換が狭いことがボトルネックである。

### 本仕様で決めること

| 項目 | 決定 |
| :--- | :--- |
| 変更層 | `shared/libs/go/llmgateway/anthropic`（types / convert / 単体テスト） |
| スコープ | `tool_result.content` の string と text/image 配列を Bifrost へ正しく変換する |
| スコープ外 | document / search_result / tool_reference の完全対応、image の URL/file source、ハンドラ以外のエージェント側履歴整形 |
| PR #68 の flatten 実装 | 採用しない（image を捨てるため） |

---

## 要件 (Requirements)

### 必須要件 (Must)

#### R1: `tool_result.content` を string と content-block 配列の両方で受理する

- `ContentBlock`（または専用フィールド）が Anthropic 互換の union を Unmarshal できること。
- 配列形式を受け取ったときに `[]ContentBlock` 全体の Unmarshal が失敗しないこと。
- 不正な形（数値など）は明確なエラーとし、サイレントに空文字へ落とさないこと。

#### R2: 文字列 `tool_result.content` の既存変換を維持する

- `content` が string のとき、従来どおり `function_call_output` の `ResponsesToolCallOutputStr` へマップすること。
- 既存の `TestConvertToBifrost_ToolUse` など string 経路のテストが失敗しないこと。

#### R3: 配列内の `text` / `image` を Bifrost multimodal output へ変換する

- 配列に `type: "text"` または `type: "image"`（base64 `source`）が含まれるとき、`ResponsesFunctionToolCallOutputBlocks` へマップすること。
- `image` は既存トップレベル変換と同様に `data:{mediaType};base64,{data}` の data URL とし、Bifrost `input_image` 相当にすること。
- text のみの配列でも、文字列 flatten に頼らず（または同等の意味を保ったうえで）変換が成功すること。推奨は OutputBlocks への統一。
- 画像を含む配列を文字列結合だけで処理してはならない（Issue #73 の本丸）。

#### R4: 変換失敗時の挙動を明確にする

- `image` ブロックで `source` 欠落または `data` 空のときは、トップレベル image と同様にエラーを返すこと。
- 本仕様スコープ外のブロック型（例: `document`）は、実装計画で「エラーにする」か「無視して text/image のみ変換する」かを一文で固定する。初期推奨は **text/image 以外を無視しつつ変換は成功** とし、必要なら後続 Issue で拡張する。

#### R5: 単体テストで回帰を固定する

最低限カバーするケース:

1. `tool_result.content` が string
2. `[{type:text,...}]`
3. `[{type:image, source:{type:base64,...}}]`
4. text と image の混在配列
5. 不正な `content`（例: 数値）でエラー

### 任意要件 (Nice to Have)

#### O1: `is_error` の伝播

- Anthropic の `tool_result.is_error` を Bifrost 側の incomplete 相当へマップする。
- 本 Issue の再現には必須ではない。

#### O2: `document` ブロックの最低限対応

- Bifrost Anthropic converter と同様に document を OutputBlocks へ載せる。
- Claude Code の Read などで PDF 等が来る場合の保険。必須ではない。

---

## 実現方針 (Implementation Approach)

### 変更ファイル（想定）

| ファイル | 変更 |
| :--- | :--- |
| `shared/libs/go/llmgateway/anthropic/types.go` | `tool_result.content` を union 受理できる型にする（`json.RawMessage` または専用 Unmarshaler。**文字列へ即 flatten しない**） |
| `shared/libs/go/llmgateway/anthropic/convert.go` | `case "tool_result"` で string → `ResponsesToolCallOutputStr`、配列 → `ResponsesFunctionToolCallOutputBlocks`。image 変換は既存トップレベルロジックを共通化する |
| `shared/libs/go/llmgateway/anthropic/convert_test.go` | R5 のケースを追加。既存 ToolUse / Image テストのリグレッションを維持 |

### 変換フロー

```mermaid
flowchart TD
  A[Anthropic message content blocks] --> B{block.type}
  B -->|tool_result| C{content 形}
  C -->|string / null| D[ResponsesToolCallOutputStr]
  C -->|array| E[各要素を走査]
  E -->|text| F[input_text block]
  E -->|image base64| G[input_image data URL]
  E -->|その他| H[無視または後続拡張]
  F --> I[ResponsesFunctionToolCallOutputBlocks]
  G --> I
  D --> J[Bifrost Input]
  I --> J
  B -->|image トップレベル| K[既存 input_image 変換]
  K --> J
```

### 設計上の決定

1. **PR #68 の `ToolResultContent`（text 結合）は採用しない。** Unmarshal 時点で image を捨てると Issue #73 を満たせない。
2. **Bifrost の OutputBlocks を正とする。** 依存スキーマが既に string / blocks の双方を持つため、ゲートウェイだけが狭める必要はない。
3. **image data URL 変換は共通化する。** トップレベル `case "image"` と `tool_result` 内 image で重複実装しない。
4. **HTTP 500 の解消だけでは完了としない。** パース成功かつ image の意味が Bifrost 入力に残っていることを受け入れ条件とする。

### 受け入れ条件

- Issue 再現 JSON（`tool_result` + image 配列、対応する assistant `tool_use` 付き）で `ConvertToBifrost` が成功する。
- 変換結果の `function_call_output` に image 相当の content block が含まれる。
- string 形式の既存経路が壊れていない。

---

## 検証シナリオ (Verification Scenarios)

Issue #73 の最小再現と期待挙動。

1. **現状の失敗形（修正前）**
   - user メッセージの content に `tool_result` があり、その `content` が `[{type:image, source:{type:base64,...}}]`
   - `ConvertToBifrost`（または `/v1/messages`）が `conversion_error` / Unmarshal エラーで失敗する
2. **string 形式（回帰）**
   - `tool_result.content` が `"File written successfully"` のとき、これまでどおり `ResponsesToolCallOutputStr` に同じ文字列が入る
3. **text 配列**
   - `content: [{type:text,text:"a"},{type:text,text:"b"}]` のとき変換が成功し、text の内容が OutputBlocks（または同等の意味保持表現）に残る
4. **image 配列（本 Issue 本丸）**
   - `content: [{type:image, source:{type:base64, media_type:image/png, data:...}}]`
   - 変換成功。`ResponsesFunctionToolCallOutputBlocks` に `input_image` があり、ImageURL が `data:image/png;base64,...` である
5. **混在配列**
   - text と image を同時に含む配列でも両方残る
6. **不正形**
   - `content: 123` など受理不能な形はエラーを返す

---

## テスト項目 (Testing for the Requirements)

### 単体テスト（主検証）

要件 R1–R5 は単体テストで完結させる。実プロバイダ呼び出しは不要。

```bash
go test ./shared/libs/go/llmgateway/anthropic/ -count=1 -run 'TestConvertToBifrost|TestConvertMessage'
```

| 要件 | 検証 |
| :--- | :--- |
| R1 / R3 / R5 | image 配列・混在配列の変換成功と OutputBlocks 断言 |
| R2 | string `tool_result` と既存 `TestConvertToBifrost_ToolUse` |
| R4 | image `source` 欠落 / 空 data、不正 content のエラー |

### ビルド・全体検証

```bash
./scripts/process/build.sh
```

Linux / Remote-SSH（Linux）の場合:

```bash
./scripts/process/build.sh --skip-etc
```

### 統合テスト（影響範囲のリグレッション）

本変更は変換ライブラリ中心のため、統合テストは LLM Gateway の既存 Anthropic 経路のリグレッションに絞る。

```bash
./scripts/process/integration_test.sh --categories "llm" --specify "TestLLMGateway|TestAnthropic"
```

Linux / Remote-SSH（Linux）の場合:

```bash
xvfb-run -a ./scripts/process/integration_test.sh --categories "llm" --specify "TestLLMGateway|TestAnthropic"
```

追加で common の短いリグレッションが必要なら:

```bash
./scripts/process/integration_test.sh --categories "common" --specify "TestAgentservice"
```

Linux:

```bash
xvfb-run -a ./scripts/process/integration_test.sh --categories "common" --specify "TestAgentservice"
```

> オプションなしの `integration_test.sh` 全カテゴリ実行は本仕様の完了条件に含めない。
