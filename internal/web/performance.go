package web

import (
	"encoding/json"
	"net/http"

	"ezink/internal/monitor"
)

// Use the same active release check for the dashboard and readiness probe.
func (a *App) serviceStatus() (database, published bool) {
	m, _, err := a.Publisher.Current()
	if err != nil {
		return a.Store.DB.Ping() == nil, false
	}
	var active bool
	err = a.Store.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM releases WHERE id=? AND status='active')", m.ID).Scan(&active)
	return err == nil, err == nil && active
}

func (a *App) performanceData(w http.ResponseWriter, r *http.Request) {
	db, site := a.serviceStatus()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Database, Published bool
		Samples             []monitor.Sample
	}{db, site, a.Performance.Samples()})
}
