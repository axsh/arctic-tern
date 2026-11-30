# 000-Tool-Result-Content-Array

> **Source Specification**: [000-Tool-Result-Content-Array.md](../ideas/000-Tool-Result-Content-Array.md)
>
> **Related Issue**: [#73](https://github.com/axsh/arctic-tern/issues/73)
>
> **Related PR (partial absorb)**: [#68](https://github.com/axsh/arctic-tern/pull/68) — Claude parser `b64b7d5` を吸収。Gateway `2a0a177` は multimodal で置き換え。`TERN_AGENT_BIND_HOST` はスコープ外。

## Goal Description

Anthropic Gateway で `tool_result.content` の string / text・image 配列を Bifrost へ正しく変換し（image 意味を保持）、Claude Code ストリームパーサで配列形式の text `tool_result` と同一メッセージ内の全 `tool_result` を保持できるようにする。

## User Review Required

None.

## Requirement Traceability

| Requirement (from Spec) | Implementation Point (Section/File) |
| :--- | :--- |
| R1 union Unmarshal（string / 配列） | `anthropic/types.go` `ToolResultContent` |
| R2 string → `ResponsesToolCallOutputStr` | `anthropic/convert.go` `case "tool_result"` |
| R3 text/image → `ResponsesFunctionToolCallOutputBlocks` | `anthropic/convert.go` + `convertImageSourceToDataURL` 共通化 |
| R4 image 欠落エラー / 未知ブロック無視 | `convertToolResultInnerBlocks` |
| R5 Gateway 単体テスト | `anthropic/convert_test.go` |
| R6 parser 配列受理（text 結合） | `claudecode/protocol.go` `toolResultText` |
| R7 全 `tool_result` 保持（break 削除） | `claudecode/protocol.go` `case "user"` |
| R8 parser 単体テスト | `claudecode/protocol_test.go` |
| O1 `is_error` / O2 document | 先送り（仕様どおり任意。本計画では実装しない） |
| BIND_HOST | スコープ外（#68 に残す） |

## Proposed Changes

### Unit tests first (TDD) — Gateway

#### [MODIFY] [shared/libs/go/llmgateway/anthropic/convert_test.go](file://shared/libs/go/llmgateway/anthropic/convert_test.go)

*   **Description**: R5 のテーブル駆動テストを追加。実装前に FAIL させる。既存 `TestConvertToBifrost_ToolUse` の `Content: "File written successfully"` は新型に合わせて更新する。
*   **Technical Design**:

```go
func TestConvertMessage_ToolResultContentForms(t *testing.T) {
	imgData := "iVBORw0KGgo="
	tests := []struct {
		name        string
		contentJSON string
		wantStr     *string // non-nil => expect ResponsesToolCallOutputStr
		wantTexts   []string
		wantImage   string // data URL suffix check; empty = no image expected
		wantErrSub  string
	}{
		{"plain string", `"hello"`, ptr("hello"), nil, "", ""},
		{"null", `null`, ptr(""), nil, "", ""},
		{"text array", `[{"type":"text","text":"a"},{"type":"text","text":"b"}]`, nil, []string{"a", "b"}, "", ""},
		{"image array", `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]`, nil, nil, "data:image/png;base64," + imgData, ""},
		{"mixed", `[{"type":"text","text":"cap"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]`, nil, []string{"cap"}, "data:image/png;base64," + imgData, ""},
		{"document ignored still succeeds", `[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"x"}},{"type":"text","text":"ok"}]`, nil, []string{"ok"}, "", ""},
		{"invalid number", `123`, nil, nil, "", "tool_result content must be a string or array"},
	}
	// For each: convertMessage with tool_result JSON; assert Type=function_call_output, CallID, Output shape.
}

func TestConvertMessage_ToolResultImageMissingSource(t *testing.T) { /* wantErr contains "image block missing source" */ }
func TestConvertMessage_ToolResultImageEmptyData(t *testing.T) { /* wantErr contains "image block has empty data" */ }
```

*   **Logic**:
    *   string / null → `Output.ResponsesToolCallOutputStr`
    *   text/image 配列 → `Output.ResponsesFunctionToolCallOutputBlocks`（`ResponsesToolCallOutputStr` は nil）
    *   image の ImageURL は `data:image/png;base64,...`
    *   不正形・欠落 source / 空 data はエラー

### Gateway types

#### [MODIFY] [shared/libs/go/llmgateway/anthropic/types.go](file://shared/libs/go/llmgateway/anthropic/types.go)

*   **Description**: `ContentBlock.Content` を `ToolResultContent` に変更し、string / 配列を保持する（flatten しない）。
*   **Technical Design**:

```go
type ContentBlock struct {
	Type      string            `json:"type"`
	Text      string            `json:"text,omitempty"`
	ID        string            `json:"id,omitempty"`
	Name      string            `json:"name,omitempty"`
	Input     json.RawMessage   `json:"input,omitempty"`
	ToolUseID string            `json:"tool_use_id,omitempty"`
	Content   ToolResultContent `json:"content,omitempty"`
	Source    *ImageSource      `json:"source,omitempty"`
}

// ToolResultContent is tool_result.content: string or []ContentBlock (not flattened).
type ToolResultContent struct {
	Str    *string
	Blocks []ContentBlock
}

func (c *ToolResultContent) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*c = ToolResultContent{}
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		c.Str = &str
		c.Blocks = nil
		return nil
	}
	var blocks []ContentBlock
	if err := json.Unmarshal(data, &blocks); err != nil {
		return fmt.Errorf("tool_result content must be a string or array of content blocks: %w", err)
	}
	c.Str = nil
	c.Blocks = blocks
	return nil
}

func (c ToolResultContent) MarshalJSON() ([]byte, error) {
	if c.Str != nil {
		return json.Marshal(*c.Str)
	}
	if c.Blocks != nil {
		return json.Marshal(c.Blocks)
	}
	return []byte("null"), nil
}

// Helper for tests / literal construction:
func ToolResultString(s string) ToolResultContent {
	return ToolResultContent{Str: &s}
}
```

*   **Logic**:
    *   Unmarshal は string → `Str`、配列 → `Blocks`、null → 空 struct。数値などはエラー。
    *   配列要素の再帰 Unmarshal で内側の `Content` も `ToolResultContent` になるが、通常の text/image には `content` キーが無いため問題にならない。

### Gateway convert

#### [MODIFY] [shared/libs/go/llmgateway/anthropic/convert.go](file://shared/libs/go/llmgateway/anthropic/convert.go)

*   **Description**: `tool_result` 分岐を multimodal 対応にし、image data URL 生成を共通化する。
*   **Technical Design**:

```go
func convertImageSourceToDataURL(src *ImageSource) (string, error) {
	if src == nil {
		return "", fmt.Errorf("image block missing source")
	}
	if src.Data == "" {
		return "", fmt.Errorf("image block has empty data")
	}
	return fmt.Sprintf("data:%s;base64,%s", src.MediaType, src.Data), nil
}

func convertToolResultInnerBlocks(blocks []ContentBlock) ([]bifrostSchemas.ResponsesMessageContentBlock, error) {
	var out []bifrostSchemas.ResponsesMessageContentBlock
	for _, b := range blocks {
		switch b.Type {
		case "text":
			text := b.Text
			out = append(out, bifrostSchemas.ResponsesMessageContentBlock{
				Type: bifrostSchemas.ResponsesInputMessageContentBlockTypeText,
				Text: &text,
			})
		case "image":
			dataURL, err := convertImageSourceToDataURL(b.Source)
			if err != nil {
				return nil, err
			}
			detail := "auto"
			out = append(out, bifrostSchemas.ResponsesMessageContentBlock{
				Type: bifrostSchemas.ResponsesInputMessageContentBlockTypeImage,
				ResponsesInputMessageContentBlockImage: &bifrostSchemas.ResponsesInputMessageContentBlockImage{
					ImageURL: &dataURL,
					Detail:   &detail,
				},
			})
		default:
			// R4: ignore document/search_result/etc.
		}
	}
	return out, nil
}
```

*   **Logic**（`case "tool_result"` 置換）:

```go
case "tool_result":
	// flush textParts as today ...
	callID := block.ToolUseID
	msgType := bifrostSchemas.ResponsesMessageTypeFunctionCallOutput
	output := &bifrostSchemas.ResponsesToolMessageOutputStruct{}
	switch {
	case block.Content.Str != nil:
		output.ResponsesToolCallOutputStr = block.Content.Str
	case block.Content.Blocks != nil:
		inner, err := convertToolResultInnerBlocks(block.Content.Blocks)
		if err != nil {
			return nil, err
		}
		// empty array after ignoring unknowns: still use OutputBlocks (may be empty slice)
		output.ResponsesFunctionToolCallOutputBlocks = inner
	default:
		// null / omitted content
		empty := ""
		output.ResponsesToolCallOutputStr = &empty
	}
	result = append(result, bifrostSchemas.ResponsesMessage{
		Type: &msgType,
		ResponsesToolMessage: &bifrostSchemas.ResponsesToolMessage{
			CallID: &callID,
			Output: output,
		},
	})
```

*   **Logic**（トップレベル `case "image"`）: 既存の data URL 組み立てを `convertImageSourceToDataURL` 呼び出しに置き換える。

### Unit tests first (TDD) — Claude Code parser

#### [MODIFY] [shared/libs/go/codingagent/claudecode/protocol_test.go](file://shared/libs/go/codingagent/claudecode/protocol_test.go)

*   **Description**: PR #68 `TestParseJSONLinesEvents_ToolResultForms` 相当を追加（実装前 FAIL）。
*   **Logic**: ケースは仕様 R8 / 検証シナリオ 7–10 どおり。

```go
func TestParseJSONLinesEvents_ToolResultForms(t *testing.T) {
	// string content → Content "ok", ToolCallID "t1"
	// array of text → "ECHO-MARK:hello"
	// two tool_result in one message → two events, order preserved
	// user without tool_result → no events
}
```

### Claude Code parser

#### [MODIFY] [shared/libs/go/codingagent/claudecode/protocol.go](file://shared/libs/go/codingagent/claudecode/protocol.go)

*   **Description**: PR #68 `b64b7d5` を吸収。`Content` を `toolResultText` にし、`break` を削除する。
*   **Technical Design**:

```go
type contentBlock struct {
	Type      string         `json:"type"`
	ID        string         `json:"id,omitempty"`
	Text      string         `json:"text,omitempty"`
	Name      string         `json:"name,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Content   toolResultText `json:"content,omitempty"`
}

// toolResultText accepts string or array of text blocks; joins text with "\n".
type toolResultText string

func (t *toolResultText) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		*t = toolResultText(str)
		return nil
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &blocks); err != nil {
		return fmt.Errorf("tool_result content must be a string or array of content blocks: %w", err)
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	*t = toolResultText(strings.Join(parts, "\n"))
	return nil
}
```

*   **Logic**（`case "user"`）:

```go
for _, block := range msg.Content {
	if block.Type == "tool_result" {
		out = append(out, &codingagent.StreamEvent{
			Type:       codingagent.EventToolResult,
			Content:    string(block.Content),
			ToolCallID: block.ToolUseID,
		})
		// no break — keep every tool_result
	}
}
```

## Step-by-Step Implementation Guide

1. [x] **Gateway unit tests (FAIL first)**: `convert_test.go` に R5 ケースを追加し、現行で FAIL することを確認する。既存 ToolUse テストの `Content` リテラルを `ToolResultString(...)` に合わせてコンパイル可能にする準備は、型変更ステップと同時でもよい（型変更前は string のまま書き、型変更時に直す）。
2. [x] **Gateway types**: `types.go` に `ToolResultContent` / `ToolResultString` を追加し、`ContentBlock.Content` を差し替える。
3. [x] **Gateway convert**: `convertImageSourceToDataURL` / `convertToolResultInnerBlocks` を追加し、`tool_result` / トップレベル `image` を更新する。
4. [x] **Gateway unit tests PASS**: 関連単体が通ることを `./scripts/process/build.sh` で確認する。
5. [x] **Claude parser unit tests (FAIL first)**: `protocol_test.go` に `TestParseJSONLinesEvents_ToolResultForms` を追加し FAIL を確認する。
6. [x] **Claude parser implement**: `protocol.go` に `toolResultText` と break 削除を入れる。
7. [x] **Claude parser unit tests PASS**: build で確認する。
8. [x] **Verify (build + selective integration)**: Verification Plan を実行する。
9. [x] **総合判定**: 計画書 Verification Plan に結果を記入する。
10. [x] **Commit / far-knowledge / push**: 意味単位で commit。全成功後に record-far-knowledge → `git push`。

## Verification Plan

### Automated Verification

Windows（本環境）:

1. **Build & Unit Tests**:
   ```bash
   ./scripts/process/build.sh
   ```
2. **Integration (LLM Gateway リグレッション)**:
   ```bash
   ./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestLLMGateway|TestAnthropic"
   ```
3. **Integration (Claude / tool_result 周辺リグレッション)**:
   ```bash
   ./scripts/process/build.sh && ./scripts/process/integration_test.sh --specify "TestAgentservice|TestClaude|TestToolResult"
   ```

> 注: 現行 `integration_test.sh` は `--categories` を持たないため、`--specify` のみを使う。

Linux / Remote-SSH の場合:

```bash
./scripts/process/build.sh --skip-etc
xvfb-run -a ./scripts/process/integration_test.sh --specify "TestLLMGateway|TestAnthropic"
xvfb-run -a ./scripts/process/integration_test.sh --specify "TestAgentservice|TestClaude|TestToolResult"
```

*   **Log Verification**: 単体ログで `function_call_output` と image data URL の断言が通ること。統合側は既存 Anthropic/Gateway 経路の失敗がないこと。

### E2E Tests

**新規 E2E は追加しない。** 理由: 変更は純ロジックの変換・パースであり、ファイルシステム / DB / 外部コマンド / 利用者向け CLI サブコマンドに該当しない（planning-rules §2.1）。受け入れは単体テスト（R5 / R8）で十分。統合は既存 llm/common のリグレッションに限定する。

### テスト項目設計（ボトムアップ）とセルフレビュー

| 順序 | 層 | テスト |
| :--- | :--- | :--- |
| 1 | C: `ToolResultContent` Unmarshal / `toolResultText` | convert_test / protocol_test の不正形・配列受理 |
| 2 | B: `convertToolResultInnerBlocks` / image data URL | convert_test の text/image/混在 |
| 3 | A: `convertMessage` / `ParseJSONLinesEvents` | 同上テーブル + 複数 tool_result |

観点チェックリスト (§8.3): 1 正常系 ✅、2 異常・境界 ✅（不正 JSON・欠落 source・空 data・null）、3 外部連携 N/A、4 変換後の Output 形状 ✅、5 状態遷移 N/A、6 設定 N/A、7 副作用なし ✅。

**セルフレビュー (§8.4)**:

1. **網羅性**: string / text 配列 / image 配列 / 混在 / 不正 / parser 複数ブロックをカバーすれば、仕様の受け入れ条件を単体で言い切れる。
2. **証拠**: OutputStr vs OutputBlocks のどちらが立つか、ImageURL 文字列まで断言する。
3. **迂回排除**: Gateway は flatten 経路を使わず OutputBlocks を直接検証する。
4. **依存**: 型 Unmarshal → inner convert → convertMessage の順で積み上げる。

### 総合判定プロセス

全テスト成功後、testing-rules §9 に従い本計画書末尾に「総合判定結果」を追記する。

### 総合判定結果

**判定**: ✅ 動作確認完了

#### テスト結果サマリ
- Build pipeline: PASS
- Gateway 単体 (`TestConvertMessage_ToolResult*` / omit empty content): PASS
- Claude parser 単体 (`TestParseJSONLinesEvents_ToolResultForms`): PASS
- Integration `--specify "TestLLMGateway|TestAnthropic"`: PASS
- Integration `--specify "TestAgentservice|TestClaude|TestToolResult"`: PASS
- 事実上スキップ: 0

#### チェック項目の結果
| # | チェック項目 | 結果 | 備考 |
|---|------------|------|------|
| 1 | スキップされたテスト | ✅ | なし |
| 2 | 部分的なエラー | ✅ | 期待どおりの gateway ERROR ログ（gpt-6-astra effort 拒否）のみ |
| 3 | 迂回処理による偽成功 | ✅ | OutputBlocks を直接断言。flatten 経路なし |
| 4 | アダプタ・コンフィグの誤適用 | ✅ | 単体は ConvertToBifrost / ParseJSONLinesEvents を直接呼び出し |
| 5 | テスト間の依存・順序問題 | ✅ | テーブル駆動の独立ケース |
| 6 | カバレッジの妥当性 | ✅ | R1–R8 を単体でカバー。omitzero 回帰も追加 |
| 7 | 外部システムの状態 | ✅ | Live Anthropic/OpenAI キー利用の統合も成功 |

#### 判定理由
仕様の受け入れ条件（image 配列の変換成功、string 回帰、parser の配列と複数 tool_result）を単体で証拠付きに確認し、関連統合も成功した。レスポンス JSON への `"content":null` 混入は `omitzero` + `IsZero` で解消済み。

## Documentation

`prompts/specifications` に該当ドキュメントなし。本変更は内部変換のため `docs/` 更新は不要。

#### 更新なし

*   公開 API 契約は Anthropic 互換のまま。新規エンドポイントなし。
