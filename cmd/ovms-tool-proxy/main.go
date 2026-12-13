package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	fenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")
	traceMu sync.Mutex
)

type traceEntry struct {
	Timestamp         string `json:"ts"`
	LatencyMS         int64  `json:"latency_ms,omitempty"`
	Model             string `json:"model"`
	Stream            bool   `json:"stream"`
	ToolsCount        int    `json:"tools_count"`
	ToolNames         []string `json:"tool_names,omitempty"`
	Status            int    `json:"status"`
	PromotedTool      string `json:"promoted_tool,omitempty"`
	PromotedArgs      string `json:"promoted_args,omitempty"`
	EvalOK            *bool  `json:"eval_ok,omitempty"`
	EvalReason        string `json:"eval_reason,omitempty"`
	JudgeVerdict      string `json:"judge_verdict,omitempty"`
	NativeTools       int    `json:"native_tool_calls"`
	RawContent        string `json:"raw_content,omitempty"`
	RequestMessages   any    `json:"request_messages,omitempty"`
	ResponseContent   string `json:"response_content,omitempty"`
	ResponseReasoning string `json:"response_reasoning,omitempty"`
	ResponseToolCalls any    `json:"response_tool_calls,omitempty"`
	Usage             any    `json:"usage,omitempty"`
}

func extractSSEMessage(sseBytes []byte) (content string, reasoning string, toolCalls []any, usage any) {
	var contentBuf, reasonBuf strings.Builder
	for _, line := range strings.Split(string(sseBytes), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if u, ok := chunk["usage"]; ok && u != nil {
			usage = u
		}
		choices, _ := chunk["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		c0, _ := choices[0].(map[string]any)
		delta, _ := c0["delta"].(map[string]any)
		if s, ok := delta["content"].(string); ok {
			contentBuf.WriteString(s)
		}
		if s, ok := delta["reasoning_content"].(string); ok {
			reasonBuf.WriteString(s)
		}
		if tcs, ok := delta["tool_calls"].([]any); ok && len(tcs) > 0 {
			toolCalls = append(toolCalls, tcs...)
		}
	}
	return contentBuf.String(), reasonBuf.String(), toolCalls, usage
}

// evaluateToolCall validates a promoted tool call against the declared OpenAI
// tool schemas (0 ms, 0 MB VRAM) so hallucinated names or missing required args
// are caught and logged before reaching the IDE/MCP server.
func evaluateToolCall(toolsSlice []any, name, argsJSON string) (bool, string) {
	var matchedSchema map[string]any
	for _, t := range toolsSlice {
		tm, ok := t.(map[string]any)
		if !ok {
			continue
		}
		fn, ok := tm["function"].(map[string]any)
		if !ok {
			continue
		}
		if fnName, _ := fn["name"].(string); fnName == name {
			matchedSchema, _ = fn["parameters"].(map[string]any)
			break
		}
	}
	if matchedSchema == nil {
		// Tool name not in declared schema list
		for _, t := range toolsSlice {
			if tm, ok := t.(map[string]any); ok {
				if fn, ok := tm["function"].(map[string]any); ok && fn["name"] == name {
					return true, "ok (no parameters schema)"
				}
			}
		}
		return false, fmt.Sprintf("unknown tool %q (not in declared tools)", name)
	}
	var parsedArgs map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &parsedArgs); err != nil {
		return false, fmt.Sprintf("invalid JSON arguments: %v", err)
	}
	if reqs, ok := matchedSchema["required"].([]any); ok {
		for _, r := range reqs {
			reqKey, _ := r.(string)
			val, exists := parsedArgs[reqKey]
			if !exists || val == nil {
				return false, fmt.Sprintf("missing required argument %q", reqKey)
			}
			if s, ok := val.(string); ok && strings.TrimSpace(s) == "" {
				return false, fmt.Sprintf("empty required argument %q", reqKey)
			}
		}
	}
	return true, "ok"
}

// callCPUJudge optionally queries a lightweight CPU judge (e.g. Ranger-Mini 0.6B GGUF
// via llama.cpp on CPU, 0 MB VRAM) to score MCP tool selection quality.
func callCPUJudge(client *http.Client, judgeEndpoint, judgeModel, userGoal, toolName, argsJSON string) string {
	if judgeEndpoint == "" {
		return ""
	}
	if judgeModel == "" {
		judgeModel = "ranger-mini"
	}
	payload, _ := json.Marshal(map[string]any{
		"model":       judgeModel,
		"temperature": 0.0,
		"max_tokens":  24,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "Evaluate whether the proposed MCP tool call accurately matches the user request and has valid arguments. Reply briefly with PASS or FAIL and a 5-word reason.",
			},
			{
				"role":    "user",
				"content": fmt.Sprintf("User request: %s\nTool: %s\nArguments: %s", userGoal, toolName, argsJSON),
			},
		},
	})
	resp, err := client.Post(judgeEndpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		return fmt.Sprintf("judge_error: %v", err)
	}
	defer resp.Body.Close()
	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil || len(res.Choices) == 0 {
		return "judge_parse_error"
	}
	return strings.TrimSpace(res.Choices[0].Message.Content)
}

func appendTrace(path string, entry traceEntry) {
	if path == "" {
		return
	}
	b, err := json.Marshal(entry)
	if err != nil {
		return
	}
	traceMu.Lock()
	defer traceMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

type parsedToolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// extractToolCall looks for a JSON tool call object {"name":"...","arguments":{...}}
// either inside a markdown ```json ... ``` fence or as a bare JSON object in content.
func extractToolCall(content string) (*parsedToolCall, bool) {
	candidates := []string{}
	if m := fenceRe.FindStringSubmatch(content); len(m) == 2 {
		candidates = append(candidates, m[1])
	}
	trimmed := strings.TrimSpace(content)
	if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			candidates = append(candidates, trimmed[start:end+1])
		}
	}
	for _, cand := range candidates {
		var tc parsedToolCall
		if err := json.Unmarshal([]byte(cand), &tc); err == nil && tc.Name != "" {
			if len(tc.Arguments) == 0 {
				tc.Arguments = json.RawMessage(`{}`)
			}
			return &tc, true
		}
	}
	return nil, false
}

func main() {
	listenAddr := flag.String("listen", "127.0.0.1:8001", "Address to listen on")
	upstreamURL := flag.String("upstream", "http://127.0.0.1:8000", "OVMS upstream base URL")
	traceFile := flag.String("trace-file", "", "Optional JSONL file to log every /chat/completions exchange")
	logBodies := flag.Bool("log-bodies", false, "Include full request_messages, response_content, response_reasoning, tool_calls, and usage in trace-file")
	evalEndpoint := flag.String("eval-endpoint", "", "Optional CPU judge OpenAI endpoint (e.g. Ranger-Mini 0.6B on llama.cpp CPU)")
	evalModel := flag.String("eval-model", "ranger-mini", "Model name for optional CPU judge")
	flag.Parse()

	client := &http.Client{Timeout: 5 * time.Minute}

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Allow-Methods", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		// Non-chat endpoints (e.g. /v3/models): pass straight through
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			proxyPassThrough(client, *upstreamURL, w, r)
			return
		}

		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		var reqMap map[string]any
		if err := json.Unmarshal(bodyBytes, &reqMap); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		clientWantsStream, _ := reqMap["stream"].(bool)
		rawTools, hasTools := reqMap["tools"]
		toolsSlice, _ := rawTools.([]any)
		var toolNames []string
		for _, t := range toolsSlice {
			if tm, ok := t.(map[string]any); ok {
				if fn, ok := tm["function"].(map[string]any); ok {
					if name, ok := fn["name"].(string); ok {
						toolNames = append(toolNames, name)
					}
				}
			}
		}
		reqModel, _ := reqMap["model"].(string)

		// Force non-streaming upstream when tools are provided so we can parse JSON tool calls cleanly
		if hasTools && len(toolsSlice) > 0 {
			reqMap["stream"] = false
			delete(reqMap, "stream_options")
			// Strip unsupported fields OVMS might reject
			delete(reqMap, "parallel_tool_calls")
		}

		reqStart := time.Now()
		forwardBytes, _ := json.Marshal(reqMap)
		upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, *upstreamURL+r.URL.Path, bytes.NewReader(forwardBytes))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		upReq.Header.Set("Content-Type", "application/json")

		upResp, err := client.Do(upReq)
		if err != nil {
			http.Error(w, fmt.Sprintf("upstream error: %v", err), http.StatusBadGateway)
			return
		}
		defer upResp.Body.Close()

		respBytes, err := io.ReadAll(upResp.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		latencyMS := time.Since(reqStart).Milliseconds()

		if upResp.StatusCode != http.StatusOK || !hasTools || len(toolsSlice) == 0 {
			te := traceEntry{
				Timestamp:  time.Now().Format(time.RFC3339),
				LatencyMS:  latencyMS,
				Model:      reqModel,
				Stream:     clientWantsStream,
				ToolsCount: len(toolsSlice),
				ToolNames:  toolNames,
				Status:     upResp.StatusCode,
			}
			if *logBodies {
				te.RequestMessages = reqMap["messages"]
				if clientWantsStream {
					c, reas, tcs, u := extractSSEMessage(respBytes)
					te.ResponseContent = c
					te.ResponseReasoning = reas
					te.ResponseToolCalls = tcs
					te.Usage = u
				} else {
					var rm map[string]any
					if json.Unmarshal(respBytes, &rm) == nil {
						te.Usage = rm["usage"]
						if ch, ok := rm["choices"].([]any); ok && len(ch) > 0 {
							if c0, ok := ch[0].(map[string]any); ok {
								if m, ok := c0["message"].(map[string]any); ok {
									te.ResponseContent, _ = m["content"].(string)
									te.ResponseReasoning, _ = m["reasoning_content"].(string)
									if tcs, ok := m["tool_calls"].([]any); ok && len(tcs) > 0 {
										te.NativeTools = len(tcs)
										te.ResponseToolCalls = tcs
									}
								}
							}
						}
					}
				}
			}
			appendTrace(*traceFile, te)
			w.Header().Set("Content-Type", upResp.Header.Get("Content-Type"))
			w.WriteHeader(upResp.StatusCode)
			_, _ = w.Write(respBytes)
			return
		}

		var respMap map[string]any
		if err := json.Unmarshal(respBytes, &respMap); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(upResp.StatusCode)
			_, _ = w.Write(respBytes)
			return
		}

		// Inspect choices[0].message.content and promote JSON tool call to standard OpenAI tool_calls
		var promotedTC *parsedToolCall
		var promotedArgsStr string
		var nativeTCCount int
		var rawContentPreview string
		var fullRespContent string
		var fullRespReasoning string
		var finalToolCalls any
		if choices, ok := respMap["choices"].([]any); ok && len(choices) > 0 {
			if c0, ok := choices[0].(map[string]any); ok {
				if msg, ok := c0["message"].(map[string]any); ok {
					existingTC, _ := msg["tool_calls"].([]any)
					nativeTCCount = len(existingTC)
					if nativeTCCount > 0 {
						finalToolCalls = existingTC
					}
					if reas, ok := msg["reasoning_content"].(string); ok {
						fullRespReasoning = reas
					}
					if content, ok := msg["content"].(string); ok {
						fullRespContent = content
						rawContentPreview = content
						if len(rawContentPreview) > 600 {
							rawContentPreview = rawContentPreview[:600] + "..."
						}
					}
					if len(existingTC) == 0 {
						if content, ok := msg["content"].(string); ok {
							if tc, found := extractToolCall(content); found {
								promotedTC = tc
								argsStr := string(tc.Arguments)
								// If arguments was a JSON string already, unquote once
								if strings.HasPrefix(argsStr, `"`) {
									var unq string
									if json.Unmarshal(tc.Arguments, &unq) == nil {
										argsStr = unq
									}
								}
								promotedArgsStr = argsStr
								callID := fmt.Sprintf("call_%d", time.Now().UnixNano()%1_000_000)
								promotedSlice := []any{
									map[string]any{
										"id":   callID,
										"type": "function",
										"function": map[string]any{
											"name":      tc.Name,
											"arguments": argsStr,
										},
									},
								}
								msg["tool_calls"] = promotedSlice
								finalToolCalls = promotedSlice
								msg["content"] = nil
								c0["finish_reason"] = "tool_calls"
								log.Printf("🔧 [TOOL-PROXY] Promoted Qwen JSON -> native tool_call: %s(%s)", tc.Name, argsStr)
							}
						}
					}
				}
			}
		}

		te := traceEntry{
			Timestamp:   time.Now().Format(time.RFC3339),
			LatencyMS:   latencyMS,
			Model:       reqModel,
			Stream:      clientWantsStream,
			ToolsCount:  len(toolsSlice),
			ToolNames:   toolNames,
			Status:      upResp.StatusCode,
			NativeTools: nativeTCCount,
			RawContent:  rawContentPreview,
			Usage:       respMap["usage"],
		}
		if *logBodies {
			te.RequestMessages = reqMap["messages"]
			te.ResponseContent = fullRespContent
			te.ResponseReasoning = fullRespReasoning
			te.ResponseToolCalls = finalToolCalls
		}
		if promotedTC != nil {
			te.PromotedTool = promotedTC.Name
			te.PromotedArgs = promotedArgsStr
			okEval, reason := evaluateToolCall(toolsSlice, promotedTC.Name, promotedArgsStr)
			te.EvalOK = &okEval
			te.EvalReason = reason
			if !okEval {
				log.Printf("⚠️ [TOOL-EVAL] Schema check failed for %s: %s", promotedTC.Name, reason)
			} else {
				log.Printf("✅ [TOOL-EVAL] Validated %s(%s)", promotedTC.Name, promotedArgsStr)
			}
			if *evalEndpoint != "" {
				lastUser := ""
				if msgs, ok := reqMap["messages"].([]any); ok {
					for i := len(msgs) - 1; i >= 0; i-- {
						if m, ok := msgs[i].(map[string]any); ok && m["role"] == "user" {
							if s, ok := m["content"].(string); ok {
								lastUser = s
								break
							}
						}
					}
				}
				te.JudgeVerdict = callCPUJudge(client, *evalEndpoint, *evalModel, lastUser, promotedTC.Name, promotedArgsStr)
				log.Printf("⚖️ [CPU-JUDGE] %s -> %s", promotedTC.Name, te.JudgeVerdict)
			}
		}
		appendTrace(*traceFile, te)

		if !clientWantsStream {
			out, _ := json.Marshal(respMap)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(out)
			return
		}

		// Emit OpenAI-compatible SSE stream
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)

		modelName, _ := respMap["model"].(string)
		created := time.Now().Unix()
		choices, _ := respMap["choices"].([]any)
		c0, _ := choices[0].(map[string]any)
		msg, _ := c0["message"].(map[string]any)
		finishReason, _ := c0["finish_reason"].(string)

		if promotedTC != nil || nativeTCCount > 0 {
			tcs, _ := msg["tool_calls"].([]any)
			outTCs := make([]any, 0, len(tcs))
			for idx, rawTC := range tcs {
				if tcMap, ok := rawTC.(map[string]any); ok {
					tcMap["index"] = idx
					outTCs = append(outTCs, tcMap)
				}
			}
			// If Qwen emitted preamble text alongside native tool_calls, emit it first
			if content, ok := msg["content"].(string); ok && content != "" {
				textChunk := map[string]any{
					"id":      fmt.Sprintf("chatcmpl-%d", created),
					"object":  "chat.completion.chunk",
					"created": created,
					"model":   modelName,
					"choices": []any{
						map[string]any{
							"index": 0,
							"delta": map[string]any{
								"role":    "assistant",
								"content": content,
							},
							"finish_reason": nil,
						},
					},
				}
				writeSSE(w, textChunk)
			}
			chunk := map[string]any{
				"id":      fmt.Sprintf("chatcmpl-%d", created),
				"object":  "chat.completion.chunk",
				"created": created,
				"model":   modelName,
				"choices": []any{
					map[string]any{
						"index": 0,
						"delta": map[string]any{
							"role":       "assistant",
							"content":    nil,
							"tool_calls": outTCs,
						},
						"finish_reason": nil,
					},
				},
			}
			writeSSE(w, chunk)
		} else {
			content, _ := msg["content"].(string)
			chunk := map[string]any{
				"id":      fmt.Sprintf("chatcmpl-%d", created),
				"object":  "chat.completion.chunk",
				"created": created,
				"model":   modelName,
				"choices": []any{
					map[string]any{
						"index": 0,
						"delta": map[string]any{
							"role":    "assistant",
							"content": content,
						},
						"finish_reason": nil,
					},
				},
			}
			writeSSE(w, chunk)
		}

		endChunk := map[string]any{
			"id":      fmt.Sprintf("chatcmpl-%d", created),
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   modelName,
			"choices": []any{
				map[string]any{
					"index":         0,
					"delta":         map[string]any{},
					"finish_reason": finishReason,
				},
			},
			"usage": respMap["usage"],
		}
		writeSSE(w, endChunk)
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})

	log.Printf("🚀 [ovms-tool-proxy] Listening on http://%s -> upstream %s (0 MB VRAM)", *listenAddr, *upstreamURL)
	log.Fatal(http.ListenAndServe(*listenAddr, nil))
}

func writeSSE(w http.ResponseWriter, obj any) {
	b, _ := json.Marshal(obj)
	_, _ = io.WriteString(w, "data: ")
	_, _ = w.Write(b)
	_, _ = io.WriteString(w, "\n\n")
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func proxyPassThrough(client *http.Client, upstream string, w http.ResponseWriter, r *http.Request) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, upstream+r.URL.RequestURI(), r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header = r.Header.Clone()
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

