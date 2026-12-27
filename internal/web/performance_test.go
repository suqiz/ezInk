package web_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPerformance(t *testing.T) {
	c := setup(t)
	for _, path := range []string{"/admin/performance", "/admin/performance/data"} {
		c.expect(c.request("GET", path, nil, false), 303)
	}
	c.login()
	w := c.request("GET", "/admin/performance", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "/performance.js") || !strings.Contains(w.Body.String(), "Network Throughput") {
		t.Fatal("missing performance view")
	}
	w = c.request("GET", "/admin/performance/data", nil, false)
	c.expect(w, 200)
	var data struct {
		Database, Published bool
		Samples             []json.RawMessage
	}
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || !data.Database || !data.Published || data.Samples == nil || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Body.String())
	}
}
