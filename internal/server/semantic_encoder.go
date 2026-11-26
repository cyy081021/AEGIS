package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"
)

const embeddingModel = "minilm-e8f8c211-mean128s32-u8-v1"

type vectorWindow struct {
	Start int       `json:"start"`
	End   int       `json:"end"`
	V     []float32 `json:"v"`
}

var embeddingClient = &http.Client{
	Timeout:       8 * time.Second,
	Transport:     &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 2},
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return errors.New("redirect disabled") },
}

func encodeText(ctx context.Context, text string) ([]vectorWindow, error) {
	u, err := url.Parse(os.Getenv("AEGIS_EMBEDDING_URL"))
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/encode" || !net.ParseIP(u.Hostname()).IsLoopback() {
		return nil, errSystemUnavailable
	}
	input, _ := json.Marshal(map[string]string{"text": text, "model": embeddingModel})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(input))
	if err != nil {
		return nil, errSystemUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := embeddingClient.Do(req)
	if err != nil {
		return nil, errSystemUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errSystemUnavailable
	}
	var reply struct {
		Model   string
		Windows []vectorWindow
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20+1))
	if err != nil || len(data) > 8<<20 || json.Unmarshal(data, &reply) != nil || reply.Model != embeddingModel || len(reply.Windows) == 0 {
		return nil, errSystemUnavailable
	}
	for _, w := range reply.Windows {
		if w.Start < 0 || w.End <= w.Start || w.End > len(text) || len(w.V) != 384 {
			return nil, errSystemUnavailable
		}
		var norm float64
		for _, v := range w.V {
			norm += float64(v) * float64(v)
		}
		if math.Abs(norm-1) > .002 {
			return nil, errSystemUnavailable
		}
	}
	return reply.Windows, nil
}
