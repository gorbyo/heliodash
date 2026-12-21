package homeassistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
)

// fakeHA answers the WebSocket commands the manager uses.
type fakeHA struct {
	mu         sync.Mutex
	token      string
	entities   []Entity
	dashboards []Dashboard
	configs    map[string]map[string]any
	saves      int
}

func (f *fakeHA) serve(t *testing.T) *httptest.Server {
	upgrader := websocket.Upgrader{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.WriteJSON(map[string]string{"type": "auth_required"})
		var auth map[string]string
		if conn.ReadJSON(&auth) != nil {
			return
		}
		if auth["access_token"] != f.token {
			conn.WriteJSON(map[string]string{"type": "auth_invalid", "message": "bad token"})
			return
		}
		conn.WriteJSON(map[string]string{"type": "auth_ok"})
		for {
			var cmd map[string]any
			if conn.ReadJSON(&cmd) != nil {
				return
			}
			answer := map[string]any{"id": cmd["id"], "type": "result", "success": true}
			f.mu.Lock()
			switch cmd["type"] {
			case "config/entity_registry/list":
				answer["result"] = f.entities
			case "lovelace/dashboards/list":
				answer["result"] = f.dashboards
			case "lovelace/dashboards/create":
				f.dashboards = append(f.dashboards, Dashboard{URLPath: cmd["url_path"].(string), Title: cmd["title"].(string)})
			case "lovelace/config/save":
				f.configs[cmd["url_path"].(string)] = cmd["config"].(map[string]any)
				f.saves++
			default:
				answer["success"] = false
				answer["error"] = map[string]string{"code": "unknown_command", "message": "unknown"}
			}
			f.mu.Unlock()
			conn.WriteJSON(answer)
		}
	}))
}

const testDashboard = `title: HelioDash
views:
  - type: sections
    title: Inverter
    sections:
      - type: grid
        cards:
          - type: heading
            heading: Live power
          - type: tile
            entity: uid:inverter_battery_soc
            name: SOC
          - type: tile
            entity: uid:inverter_gone
          - type: history-graph
            entities:
              - entity: uid:inverter_battery_soc
              - entity: uid:inverter_gone
          - type: history-graph
            entities:
              - entity: uid:inverter_gone
`

func newTestManager(t *testing.T, ha *fakeHA) *Manager {
	srv := ha.serve(t)
	t.Cleanup(srv.Close)
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	return NewManager(New(url, "token"), filepath.Join(t.TempDir(), "homeassistant.json"))
}

func TestSyncCreatesThenUpdatesOnlyOnChange(t *testing.T) {
	ha := &fakeHA{
		token:    "token",
		entities: []Entity{{EntityID: "sensor.my_soc", UniqueID: "inverter_battery_soc", Platform: "mqtt"}, {EntityID: "sensor.other", UniqueID: "inverter_battery_soc", Platform: "template"}},
		configs:  map[string]map[string]any{},
	}
	m := newTestManager(t, ha)
	ctx := context.Background()

	if got, err := m.Sync(ctx, "HelioDash", testDashboard, false); err != nil || got.Status != "off" {
		t.Fatalf("sync before create = %+v, %v", got, err)
	}
	got, err := m.Sync(ctx, "HelioDash", testDashboard, true)
	if err != nil || got.Status != "created" || got.Missing != 3 {
		t.Fatalf("create = %+v, %v", got, err)
	}
	if !m.State().Managed {
		t.Fatal("not managed after create")
	}
	if len(got.MissingIDs) != 1 || got.MissingIDs[0] != "inverter_gone" {
		t.Fatalf("missing ids = %v", got.MissingIDs)
	}

	saved, _ := json.Marshal(ha.configs[DashboardPath])
	text := string(saved)
	if !strings.Contains(text, `"entity":"sensor.my_soc"`) || strings.Contains(text, "uid:") || strings.Contains(text, "gone") {
		t.Fatalf("saved config: %s", text)
	}
	// One tile and one graph are left, besides the heading.
	cards := ha.configs[DashboardPath]["views"].([]any)[0].(map[string]any)["sections"].([]any)[0].(map[string]any)["cards"].([]any)
	if len(cards) != 3 {
		t.Fatalf("cards = %d: %s", len(cards), text)
	}

	if got, err := m.Sync(ctx, "HelioDash", testDashboard, false); err != nil || got.Status != "unchanged" || ha.saves != 1 {
		t.Fatalf("same sync = %+v, %v, saves %d", got, err, ha.saves)
	}
	changed := strings.Replace(testDashboard, "name: SOC", "name: Battery", 1)
	if got, err := m.Sync(ctx, "HelioDash", changed, false); err != nil || got.Status != "updated" || ha.saves != 2 {
		t.Fatalf("changed sync = %+v, %v, saves %d", got, err, ha.saves)
	}

	// Deleted in Home Assistant: the next automatic sync lets it go.
	ha.dashboards = nil
	if got, err := m.Sync(ctx, "HelioDash", changed, false); err != nil || got.Status != "removed" || m.State().Managed {
		t.Fatalf("sync after delete = %+v, %v", got, err)
	}
}

func TestSyncRefusedLogin(t *testing.T) {
	ha := &fakeHA{token: "other", configs: map[string]map[string]any{}}
	m := newTestManager(t, ha)
	if _, err := m.Sync(context.Background(), "HelioDash", testDashboard, true); err == nil || !strings.Contains(err.Error(), "login refused") {
		t.Fatalf("err = %v", err)
	}
}
