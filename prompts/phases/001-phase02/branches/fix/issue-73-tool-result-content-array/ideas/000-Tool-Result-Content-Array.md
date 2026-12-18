# 000: `tool_result.content` 配列対応（Gateway multimodal + Claude Code parser）

> **関連 Issue**: [axsh/arctic-tern#73](https://github.com/axsh/arctic-tern/issues/73)
>
> **関連 PR（吸収方針）**: [axsh/arctic-tern#68](https://github.com/axsh/arctic-tern/pull/68)
>
> - Gateway の `2a0a177`（配列を text 結合して文字列化）は **採用しない**。Issue #73 の multimodal 変換で置き換える。
> - Claude Code parser の `b64b7d5`（配列受理 + 同一メッセージ内の全 `tool_result` 保持）は **本ブランチへ吸収する**。
> - `TERN_AGENT_BIND_HOST`（`65579f1`）は **本仕様のスコープ外**。PR #68 側に残す。

## 背景 (Background)

配列形式の `tool_result.content` は、次の 2 レイヤで別々に問題になる。

1. **LLM Gateway（Anthropic → Bifrost）** — Issue #73  
   履歴に image 配列付き `tool_result` が含まれると Unmarshal 失敗 → HTTP 500 / `conversion_error`。
2. **Claude Code ストリームパーサ** — PR #68 の一部  
   MCP 等が返す text 配列をデコードできず内容が欠落する。加えて同一 user メッセージ内の複数 `tool_result` のうち先頭だけしか保持しない。

PR #68 は上記に加え `TERN_AGENT_BIND_HOST` も含むが、bind host は tool_result 問題と無関係のため本仕様では扱わない。Gateway 側の #68 実装は text flatten のみで image を捨てるため、Issue #73 の要件を満たさない。本仕様では Gateway を multimodal 対応で置き換え、Claude parser 修正は同梱する。

### Gateway 側の現状

`shared/libs/go/llmgateway/anthropic` の `ContentBlock.Content` が `string` 固定である。Anthropic Messages API では `tool_result.content` は string または content block 配列（`text` / `image` / `document` など）である。

再現断片:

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

トップレベル message の `type: "image"` は既に Bifrost `input_image` へ変換できるが、`tool_result` 内 image はパース失敗で到達しない。Bifrost は `ResponsesToolCallOutputStr` と `ResponsesFunctionToolCallOutputBlocks` の双方を持つ。

### Claude Code parser 側の現状

`shared/libs/go/codingagent/claudecode/protocol.go` の `contentBlock.Content` も `string` 固定で、配列形式の MCP `tool_result` を読めない。また `tool_result` 検出後に `break` しており、同一メッセージ内の後続 `tool_result` が落ちる。

`codingagent.StreamEvent.Content` は文字列のため、parser 層では text 結合が妥当である（Gateway の multimodal 保持とは役割が異なる）。

### 本仕様で決めること

| 項目 | 決定 |
| :--- | :--- |
| Gateway 変更層 | `shared/libs/go/llmgateway/anthropic`（types / convert / 単体テスト） |
| Claude parser 変更層 | `shared/libs/go/codingagent/claudecode`（protocol / 単体テスト） |
| Gateway スコープ | string と text/image 配列を Bifrost へ正しく変換（image 意味を保持） |
| Claude parser スコープ | 配列の text 受理、同一メッセージ内の全 `tool_result` を保持（PR #68 `b64b7d5` 相当） |
| スコープ外 | `TERN_AGENT_BIND_HOST`、document / search_result の完全対応、image の URL/file source |
| PR #68 Gateway flatten | 採用しない（image を捨てるため） |

---

## 要件 (Requirements)

### 必須要件 (Must) — Gateway（Issue #73）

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

#### R5: Gateway 単体テストで回帰を固定する

最低限カバーするケース:

1. `tool_result.content` が string
2. `[{type:text,...}]`
3. `[{type:image, source:{type:base64,...}}]`
4. text と image の混在配列
5. 不正な `content`（例: 数値）でエラー

### 必須要件 (Must) — Claude Code parser（PR #68 吸収）

#### R6: parser が配列形式の `tool_result.content` を受理する

- string と text ブロック配列の両方をデコードできること。
- 配列時は text ブロックを結合して `StreamEvent.Content`（string）へ載せることでよい（イベントモデルが文字列のため）。
- null は空文字として扱ってよい。

#### R7: 同一メッセージ内のすべての `tool_result` を保持する

- 先頭の `tool_result` で打ち切らず、出現順に複数の `EventToolResult` を出すこと。
- `ToolCallID`（`tool_use_id`）を各イベントに保持すること。

#### R8: Claude parser 単体テストで回帰を固定する

最低限カバーするケース（PR #68 の `TestParseJSONLinesEvents_ToolResultForms` 相当）:

1. string content
2. text 配列（MCP 形式）
3. 同一メッセージ内の複数 `tool_result`（順序維持）
4. `tool_result` なしの user メッセージ（イベントなし）

### 任意要件 (Nice to Have)

#### O1: `is_error` の伝播（Gateway）

- Anthropic の `tool_result.is_error` を Bifrost 側の incomplete 相当へマップする。
- 本 Issue の再現には必須ではない。

#### O2: `document` ブロックの最低限対応（Gateway）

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
| `shared/libs/go/codingagent/claudecode/protocol.go` | PR #68 `b64b7d5` 相当: 配列受理の Unmarshaler、全 `tool_result` 保持（`break` 削除） |
| `shared/libs/go/codingagent/claudecode/protocol_test.go` | R8 のケースを追加 |

### Gateway 変換フロー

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

### レイヤ役割の分担

```mermaid
flowchart LR
  subgraph gateway [LLM Gateway]
    G1[string / text / image 配列]
    G2[Bifrost OutputStr or OutputBlocks]
    G1 --> G2
  end
  subgraph parser [Claude Code parser]
    P1[string / text 配列]
    P2[StreamEvent.Content string]
    P1 --> P2
  end
  note1[Gateway は image を保持]
  note2[parser は SSE/イベント用に text 化でよい]
```

### 設計上の決定

1. **PR #68 の Gateway `ToolResultContent`（text 結合）は採用しない。** Unmarshal 時点で image を捨てると Issue #73 を満たせない。
2. **Bifrost の OutputBlocks を Gateway の正とする。** 依存スキーマが既に string / blocks の双方を持つ。
3. **image data URL 変換は共通化する。** トップレベル `case "image"` と `tool_result` 内 image で重複実装しない。
4. **Claude parser は PR #68 `b64b7d5` をほぼそのまま吸収する。** `StreamEvent.Content` が string のため text 結合はここだけ妥当。
5. **`TERN_AGENT_BIND_HOST` は本ブランチに入れない。** PR #68 に残し、tool_result 系が本ブランチへ移ったあとに #68 を整理する。
6. **HTTP 500 の解消だけでは Gateway 完了としない。** パース成功かつ image の意味が Bifrost 入力に残っていることを受け入れ条件とする。

### 受け入れ条件

- Issue #73 再現 JSON（`tool_result` + image 配列、対応する assistant `tool_use` 付き）で `ConvertToBifrost` が成功し、image 相当の content block が残る。
- string 形式の既存 Gateway 経路が壊れていない。
- Claude Code parser が MCP 形式の text 配列 `tool_result` を読め、同一メッセージ内の複数 `tool_result` をすべて保持する。

### PR #68 との関係（完了後）

| #68 のコミット | 本ブランチでの扱い |
| :--- | :--- |
| `2a0a177` Gateway flatten | 本仕様の R1–R5 で置き換え（supersede） |
| `b64b7d5` Claude parser | 本仕様の R6–R8 で吸収 |
| `65579f1` BIND_HOST | 未取り込み。#68 に残すか別 PR |

---

## 検証シナリオ (Verification Scenarios)

### Gateway（Issue #73）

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

### Claude Code parser（PR #68 吸収）

7. **string content**
   - `{"type":"tool_result","tool_use_id":"t1","content":"ok"}` → `EventToolResult` 1 件、Content `"ok"`、ToolCallID `"t1"`
8. **text 配列（MCP 形式）**
   - `content: [{"type":"text","text":"ECHO-MARK:hello"}]` → Content `"ECHO-MARK:hello"`
9. **同一メッセージ内の複数 tool_result**
   - 2 つの `tool_result`（string と text 配列）→ イベント 2 件、順序と ToolCallID を維持
10. **tool_result なし**
    - text のみの user メッセージ → `EventToolResult` を出さない

---

## テスト項目 (Testing for the Requirements)

### 単体テスト（主検証）

```bash
go test ./shared/libs/go/llmgateway/anthropic/ -count=1 -run 'TestConvertToBifrost|TestConvertMessage'
go test ./shared/libs/go/codingagent/claudecode/ -count=1 -run 'TestParseJSONLinesEvents_ToolResultForms|TestParseJSONLinesEvents'
```

| 要件 | 検証 |
| :--- | :--- |
| R1 / R3 / R5 | image 配列・混在配列の変換成功と OutputBlocks 断言 |
| R2 | string `tool_result` と既存 `TestConvertToBifrost_ToolUse` |
| R4 | image `source` 欠落 / 空 data、不正 content のエラー |
| R6 / R7 / R8 | `TestParseJSONLinesEvents_ToolResultForms` 相当 |

### ビルド・全体検証

```bash
./scripts/process/build.sh
```

Linux / Remote-SSH（Linux）の場合:

```bash
./scripts/process/build.sh --skip-etc
```

### 統合テスト（影響範囲のリグレッション）

Gateway 変換と Claude Code イベント経路の両方に触るため、llm と common を絞って確認する。

```bash
./scripts/process/integration_test.sh --categories "llm" --specify "TestLLMGateway|TestAnthropic"
./scripts/process/integration_test.sh --categories "common" --specify "TestAgentservice|TestClaude|TestToolResult"
```

Linux / Remote-SSH（Linux）の場合:

```bash
xvfb-run -a ./scripts/process/integration_test.sh --categories "llm" --specify "TestLLMGateway|TestAnthropic"
xvfb-run -a ./scripts/process/integration_test.sh --categories "common" --specify "TestAgentservice|TestClaude|TestToolResult"
```

> オプションなしの `integration_test.sh` 全カテゴリ実行は本仕様の完了条件に含めない。
