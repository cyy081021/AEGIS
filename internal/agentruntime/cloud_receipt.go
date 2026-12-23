package agentruntime

import "encoding/json"

type CloudUsage struct {
	Input      *int64 `json:"input_tokens"`
	Output     *int64 `json:"output_tokens"`
	Reasoning  *int64 `json:"reasoning_tokens"`
	CacheHit   *int64 `json:"cache_hit_input_tokens"`
	CacheWrite *int64 `json:"cache_write_input_tokens"`
	Uncached   *int64 `json:"uncached_input_tokens"`
}

type CloudReceipt struct {
	HTTPStatus         int         `json:"http_status,omitempty"`
	RequestID          string      `json:"request_id,omitempty"`
	Model              string      `json:"response_model,omitempty"`
	Stage              string      `json:"stage"`
	CredentialRedacted bool        `json:"credential_redacted,omitempty"`
	UsageState         string      `json:"usage_status"`
	Usage              *CloudUsage `json:"usage"`
}

func (r *CloudReceipt) measure(provider string, raw json.RawMessage) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	var billed struct {
		Input  *int64 `json:"prompt_tokens"`
		Output *int64 `json:"completion_tokens"`
		Hit    *int64 `json:"prompt_cache_hit_tokens"`
		Miss   *int64 `json:"prompt_cache_miss_tokens"`
		Prompt struct {
			Hit   *int64 `json:"cached_tokens"`
			Write *int64 `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`
		Completion struct {
			Reasoning *int64 `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	}
	r.UsageState = "invalid"
	if json.Unmarshal(raw, &billed) != nil {
		return
	}
	u := CloudUsage{Input: billed.Input, Output: billed.Output, Reasoning: billed.Completion.Reasoning}
	if provider == "deepseek" {
		u.CacheHit, u.Uncached = billed.Hit, billed.Miss
	} else {
		u.CacheHit, u.CacheWrite = billed.Prompt.Hit, billed.Prompt.Write
	}
	for _, n := range []*int64{u.Input, u.Output, u.Reasoning, u.CacheHit, u.CacheWrite, u.Uncached} {
		if n != nil && (*n < 0 || *n > 1<<30) {
			return
		}
	}
	if u.Input != nil && u.CacheHit != nil {
		if *u.CacheHit > *u.Input {
			return
		}
		remaining := *u.Input - *u.CacheHit
		if u.CacheWrite != nil {
			if *u.CacheWrite > remaining {
				return
			}
			remaining -= *u.CacheWrite
			u.Uncached = &remaining
		} else if provider == "deepseek" {
			if u.Uncached != nil && *u.Uncached != remaining {
				return
			}
		} else {
			u.Uncached = &remaining
		}
	}
	if u.Output != nil && u.Reasoning != nil && *u.Reasoning > *u.Output {
		return
	}
	if u.Input == nil && u.Output == nil {
		return
	}
	r.Usage = &u
	r.UsageState = "reported"
}
