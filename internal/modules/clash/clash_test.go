package clash

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

func int64Ptr(v int64) *int64 { return &v }

func makeConn(cid string, up, down int64, start, host string, chains []string) RawConnection {
	if chains == nil {
		chains = []string{"ISP-US", "ISP"}
	}
	return RawConnection{
		ID: cid,
		Metadata: RawMetadata{
			Network:         "tcp",
			Type:            "HTTPS",
			DestinationPort: "443",
			Host:            host,
			Process:         "language_server",
			ProcessPath:     "/Applications/Antigravity.app/Contents/Resources/bin/language_server",
		},
		Upload:      up,
		Download:    down,
		Start:       start,
		Chains:      chains,
		Rule:        "ProcessPathRegex",
		RulePayload: "(?i).*Antigravity\\.app.*",
	}
}

func TestNormalizationAndRootDomain(t *testing.T) {
	if got := NormalizeAppName("language_server", "/Applications/Antigravity.app/Contents/Resources/bin/language_server"); got != "Antigravity" {
		t.Fatalf("expected Antigravity, got %s", got)
	}
	if got := NormalizeAppName("curl", "/usr/bin/curl"); got != "curl" {
		t.Fatalf("expected curl, got %s", got)
	}
	if got := NormalizeAppName("chrome.exe", `C:\Program Files\Google\Chrome\Application\chrome.exe`); got != "chrome" {
		t.Fatalf("expected chrome, got %s", got)
	}
	if got := NormalizeAppName("", `C:\Users\me\AppData\Local\Programs\Antigravity\Antigravity.EXE`); got != "Antigravity" {
		t.Fatalf("expected Antigravity, got %s", got)
	}
	if got := NormalizeAppName("", ""); got != "System / Unknown" {
		t.Fatalf("expected System / Unknown, got %s", got)
	}
	t3Cases := []struct {
		proc, path string
	}{
		{"T3 Code (Beta) Helper", "/Applications/T3 Code (Beta).app/Contents/Frameworks/T3 Code (Beta) Helper.app/Contents/MacOS/T3 Code (Beta) Helper"},
		{"T3 Code", "/Applications/T3 Code.app/Contents/MacOS/T3 Code"},
		{"cloudflared", "/Users/me/.t3/tools/cloudflared/2026.12.2/darwin-arm64/cloudflared"},
		{"t3", "/Users/me/.t3/bin/t3"},
		{"t3.exe", `C:\Users\me\.t3\bin\t3.exe`},
	}
	for _, tc := range t3Cases {
		if got := NormalizeAppName(tc.proc, tc.path); got != "T3 Code" {
			t.Fatalf("NormalizeAppName(%q, %q) = %q, want T3 Code", tc.proc, tc.path, got)
		}
	}

	if !MatchTargetChain([]string{"ISP-US", "ISP"}, "ISP") || !MatchTargetChain([]string{"isp-jp"}, "ISP") {
		t.Fatal("expected ISP chain match")
	}
	if MatchTargetChain([]string{"DIRECT"}, "ISP") || MatchTargetChain([]string{"ISPNODE"}, "ISP") {
		t.Fatal("unexpected ISP chain match")
	}

	cases := map[string]string{
		"daily-cloudcode-pa.googleapis.com": "googleapis.com",
		"a.b.cdn.example.co.uk.":            "example.co.uk",
		"img.static.foo.com.cn:443":         "foo.com.cn",
		"1.1.1.1:443":                       "1.1.1.1",
		"[2001:4860:4860::8888]:443":        "2001:4860:4860::8888",
		"localhost":                         "localhost",
		"__other__":                         "__other__",
	}
	for in, want := range cases {
		if got := ExtractRootDomain(in); got != want {
			t.Errorf("ExtractRootDomain(%q) = %q, want %q", in, got, want)
		}
	}

	eps := CandidateEndpoints(core.DefaultConfig())
	foundFallback := false
	for _, ep := range eps {
		if ep.Kind == "unix" && ep.Target == "/tmp/verge/verge-mihomo.sock" {
			foundFallback = true
		}
	}
	if !foundFallback {
		t.Fatal("expected /tmp/verge/verge-mihomo.sock in candidate endpoints")
	}
}

func TestBillingCycle(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	c := core.ComputeBillingCycle(time.Date(2026, 12, 27, 2, 0, 0, 0, loc), 29, 0)
	if c.StartDate != "2026-11-29" || c.EndDate != "2026-12-28" || c.TotalDays != 30 {
		t.Fatalf("unexpected cycle: %+v", c)
	}
	febNonLeap := core.ComputeBillingCycle(time.Date(2025, 2, 20, 10, 0, 0, 0, loc), 29, 0)
	if febNonLeap.NextResetDate != "2025-02-28" {
		t.Fatalf("expected Feb 28 clamp, got %s", febNonLeap.NextResetDate)
	}
	febLeap := core.ComputeBillingCycle(time.Date(2024, 2, 20, 10, 0, 0, 0, loc), 29, 0)
	if febLeap.NextResetDate != "2024-02-29" {
		t.Fatalf("expected Feb 29 on leap year, got %s", febLeap.NextResetDate)
	}
}

func TestCollectorAuditGroupingCardinalityAndCSV(t *testing.T) {
	tmp := t.TempDir()
	db, err := core.OpenDB(filepath.Join(tmp, "localmonitor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	store, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	cfgStore := core.NewConfigStore(tmp)
	col := NewCollector(store, cfgStore, nil)

	loc := time.FixedZone("CST", 8*3600)
	t0 := time.Date(2026, 12, 27, 10, 0, 0, 0, loc)
	col.collectorStartTime = t0

	// Tick 0: baseline
	col.ProcessSnapshot(ConnectionsResp{
		UploadTotal:   int64Ptr(1000),
		DownloadTotal: int64Ptr(2000),
	}, "ISP", t0, "unix:1:100:1", 1.0)

	// Tick 1: kernel +500/+1500, observed +400/+1200 (+ underlay excluded from observed)
	t1 := t0.Add(time.Second)
	underlay := makeConn("u1", 5000, 5000, t1.Format(time.RFC3339), "", []string{"Taiwan"})
	underlay.Metadata.Process = ""
	underlay.Metadata.ProcessPath = ""
	underlay.Rule = ""
	underlay.RulePayload = ""

	col.ProcessSnapshot(ConnectionsResp{
		UploadTotal:   int64Ptr(1500),
		DownloadTotal: int64Ptr(3500),
		Connections: []RawConnection{
			makeConn("c1", 300, 900, t1.Format(time.RFC3339), "a.googleapis.com", nil),
			makeConn("c2", 100, 300, t1.Format(time.RFC3339), "b.googleapis.com", nil),
			underlay,
		},
	}, "ISP", t1, "unix:1:100:1", 1.0)

	// Tick 2: sampling gap (10s later)
	t2 := t1.Add(10 * time.Second)
	col.ProcessSnapshot(ConnectionsResp{
		UploadTotal:   int64Ptr(1600),
		DownloadTotal: int64Ptr(3600),
		Connections: []RawConnection{
			makeConn("c1", 400, 1000, t1.Format(time.RFC3339), "a.googleapis.com", nil),
		},
	}, "ISP", t2, "unix:1:100:1", 1.0)

	// Tick 3: kernel restart
	t3 := t2.Add(time.Second)
	col.ProcessSnapshot(ConnectionsResp{
		UploadTotal:   int64Ptr(50),
		DownloadTotal: int64Ptr(80),
		Connections: []RawConnection{
			makeConn("c3", 50, 80, t3.Format(time.RFC3339), "api.github.com", nil),
		},
	}, "ISP", t3, "unix:1:200:2", 1.0)

	if err := col.Flush(true); err != nil {
		t.Fatal(err)
	}

	analytics := NewAnalytics(db, store, cfgStore, col)
	audit := analytics.GetAuditSummary("2026-12-27", "2026-12-27")
	if audit.KernelTotalBytes != 2200 || audit.ObservedTotalBytes != 1800 || audit.UnattributedBytes != 400 {
		t.Fatalf("unexpected audit totals: %+v", audit)
	}
	if audit.SamplingGaps != 1 || audit.CoreResets != 1 {
		t.Fatalf("expected 1 gap and 1 reset: %+v", audit)
	}

	grouped := analytics.GetTopDomains("custom", "target", 10, true, "2026-12-27", "2026-12-27")
	if len(grouped.Items) != 1 || grouped.Items[0].Host != "googleapis.com" || grouped.Items[0].SubdomainCount != 2 || grouped.Items[0].TotalBytes != 1800 {
		t.Fatalf("unexpected grouped domains: %+v", grouped)
	}

	dd, err := analytics.GetDrilldown("root_domain", "googleapis.com", "", "custom", "target", "2026-12-27", "2026-12-27")
	if err != nil || dd.TotalBytes != 1800 || len(dd.ByDomain) != 2 {
		t.Fatalf("unexpected root_domain drilldown: %+v, err=%v", dd, err)
	}

	fname, csvBytes, err := analytics.ExportCSV("domains", "custom", "target", true, "2026-12-27", "2026-12-27")
	if err != nil || fname != "localmonitor-domains-custom.csv" || !strings.Contains(string(csvBytes), "googleapis.com,1,2,") {
		t.Fatalf("unexpected csv export: fname=%s err=%v body=%s", fname, err, string(csvBytes))
	}

	// Verify cardinality cap
	col.maxDailyHosts = 2
	t4 := t3.Add(time.Second)
	col.ProcessSnapshot(ConnectionsResp{
		Connections: []RawConnection{
			makeConn("h1", 10, 20, t4.Format(time.RFC3339), "overflow.example.com", nil),
		},
	}, "ISP", t4, "unix:1:200:2", 1.0)
	_ = col.Flush(false)
	var hasOther int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM traffic_buckets WHERE effective_host = ?`, OverflowHostLabel).Scan(&hasOther)
	if hasOther == 0 {
		t.Fatal("expected overflow host bucket __other__")
	}
}
