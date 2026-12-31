package store

import (
	"testing"
	"time"
)

func TestSessionInventoryUpgradeAndGrouping(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	_, err = st.db.Exec(`INSERT INTO sessions(token_hash,last_used,expires,idle)
 VALUES('legacy',?1,?2,0),('legacy-api',?1,?2,?3)`, now.UnixNano(), now.Add(time.Hour).UnixNano(), int64(15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i, token := range []string{"browser1", "browser2", "other"} {
		prior := ""
		if i == 1 {
			prior = "browser1"
		}
		if err := st.AddClientSession(token, now, now.Add(time.Hour), 0, "web", prior, SessionAgent{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddSession("expired", now, now.Add(time.Second), 0); err != nil {
		t.Fatal(err)
	}
	list, err := st.Sessions("browser1", now.Add(time.Minute))
	if err != nil || len(list) != 5 {
		t.Fatal("expiry or migration")
	}
	group := ""
	legacy := map[string]int{}
	for _, row := range list {
		if row.Current {
			group = row.Device
		}
		if row.Created == nil {
			legacy[row.Client]++
		}
	}
	if legacy["web"] != 1 || legacy["api"] != 1 {
		t.Fatal("expected a legacy web and API session without fabricated login times")
	}
	if group == "" {
		t.Fatal("missing current device")
	}
	n, err := st.RevokeSessions("other", group, now.Add(time.Minute))
	if n != 2 || err != nil {
		t.Fatal("browser sessions not revoked as one group")
	}
}

func TestSessionAgentLifetime(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	if err := st.AddClientSession("browser", now, now.Add(time.Hour), 0, "web", "", SessionAgent{Browser: "Safari"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	observed := SessionAgent{Browser: "Chrome", Platform: "iOS"}
	if live, err := st.TouchClientSession("browser", now, observed); err != nil || !live {
		t.Fatal("expected live session", err)
	}
	list, err := st.Sessions("browser", now)
	if err != nil || len(list) != 1 || list[0].Browser != "Safari" || list[0].Platform != "iOS" {
		t.Fatal("expected original browser and newly reported platform", err)
	}
	if live, err := st.TouchClientSession("browser", now.Add(time.Hour), observed); err != nil || live {
		t.Fatal("expected expired session", err)
	}
	var n int
	if err := st.db.QueryRow("SELECT count(*) FROM session_agents").Scan(&n); err != nil || n != 0 {
		t.Fatal("session labels outlived their session", err)
	}
}
