package agentruntime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProviderClassifiesResponses(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		want           error
	}{
		{"draft", `{"choices":[{"finish_reason":"stop","message":{"content":"{\"summary\":\"A sample\",\"citations\":[1]}"}}]}`, nil},
		{"explicit refusal", `{"choices":[{"finish_reason":"stop","message":{"refusal":"declined"}}]}`, errRefused},
		{"filter", `{"choices":[{"finish_reason":"content_filter","message":{}}]}`, errRefused},
		{"unsourced", `{"choices":[{"finish_reason":"stop","message":{"content":"{\"summary\":\"Hi\",\"citations\":[]}"}}]}`, errOutput},
		{"wrong model", `{"model":"other","choices":[{"finish_reason":"stop","message":{"content":"{\"summary\":\"Hi\",\"citations\":[1]}"}}]}`, errOutput},
		{"untrusted mutation", `{"choices":[{"finish_reason":"stop","message":{"content":"{\"summary\":\"sample\",\"citations\":[1],\"confirmed\":true}"}}]}`, errOutput},
		{"unresolved citation", `{"choices":[{"finish_reason":"stop","message":{"content":"{\"summary\":\"sample\",\"citations\":[2]}"}}]}`, errOutput},
		{"tool request", `{"choices":[{"finish_reason":"tool_calls","message":{"tool_calls":[{}]}}]}`, errOutput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(tc.response)) }))
			defer s.Close()
			ps, err := NewProviders(s.URL+"/v1/chat/completions", "synthetic", false)
			if err != nil {
				t.Fatal(err)
			}
			d, err := ps["local"].Invoke(context.Background(), []Message{{"user", "ordinary text"}}, 1)
			if !errors.Is(err, tc.want) {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if tc.want == nil && d.Summary != "A sample" {
				t.Fatal(d)
			}
		})
	}
}
func TestRefuseArbitraryEndpoints(t *testing.T) {
	for _, endpoint := range []string{"https://example.com/v1/chat/completions", "http://localhost:8080/v1/chat/completions", "http://127.0.0.1:80/else", "http://a@127.0.0.1:81/v1/chat/completions"} {
		if _, err := NewProviders(endpoint, "fixed", false); err == nil {
			t.Fatal(endpoint)
		}
	}
	ps, err := NewProviders("", "", false)
	if err != nil || ps["mock-wait"] != nil {
		t.Fatal("unexpected test provider")
	}
}
