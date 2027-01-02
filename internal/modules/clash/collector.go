package clash

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

const (
	MaxDailyUniqueHosts = 5000
	OverflowHostLabel   = "__other__"
	pruneInterval       = 6 * time.Hour
)

var appBundleRe = regexp.MustCompile(`/([^/]+)\.app(?:/|$)`)

func stripExeSuffix(name string) string {
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		return name[:len(name)-4]
	}
	return name
}

func NormalizeAppName(process, processPath string) string {
	path := strings.TrimSpace(processPath)
	proc := strings.TrimSpace(process)
	if path != "" {
		norm := strings.ReplaceAll(path, `\`, "/")
		low := strings.ToLower(norm)
		if strings.Contains(low, "/.t3/") {
			return "T3 Code"
		}
		if m := appBundleRe.FindStringSubmatch(path); len(m) == 2 {
			name := m[1]
			lowerName := strings.ToLower(name)
			if lowerName == "t3 code" || strings.HasPrefix(lowerName, "t3 code ") {
				return "T3 Code"
			}
			return name
		}
	}
	if proc != "" {
		return stripExeSuffix(proc)
	}
	if path != "" {
		norm := strings.ReplaceAll(path, `\`, "/")
		base := filepath.Base(strings.TrimRight(norm, "/"))
		if base != "" && base != "." && base != "/" {
			return stripExeSuffix(base)
		}
	}
	return "System / Unknown"
}

func MatchTargetChain(chains []string, targetChain string) bool {
	target := strings.ToLower(strings.TrimSpace(targetChain))
	if target == "" {
		return false
	}
	prefix := target + "-"
	for _, item := range chains {
		norm := strings.ToLower(strings.TrimSpace(item))
		if norm == target || strings.HasPrefix(norm, prefix) {
			return true
		}
	}
	return false
}

func extractEffectiveHost(m RawMetadata) string {
	if h := strings.TrimSpace(m.Host); h != "" {
		return h
	}
	if sh := strings.TrimSpace(m.SniffHost); sh != "" {
		return sh
	}
	ip := strings.TrimSpace(m.DestinationIP)
	port := strings.TrimSpace(m.DestinationPort)
	if ip != "" {
		if port != "" {
			return ip + ":" + port
		}
		return ip
	}
	return "(unknown)"
}

func parseISO(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func parseConnection(raw RawConnection, targetChain, nowISO, firstSeen string) ConnRecord {
	chains := make([]string, 0, len(raw.Chains))
	for _, c := range raw.Chains {
		if c != "" {
			chains = append(chains, c)
		}
	}
	proxyNode := "DIRECT"
	proxyGroup := "DIRECT"
	if len(chains) > 0 {
		proxyNode = chains[0]
		proxyGroup = chains[len(chains)-1]
	}
	chainsBytes, _ := json.Marshal(chains)
	proc := strings.TrimSpace(raw.Metadata.Process)
	procPath := strings.TrimSpace(raw.Metadata.ProcessPath)
	up := raw.Upload
	if up < 0 {
		up = 0
	}
	down := raw.Download
	if down < 0 {
		down = 0
	}
	isTarget := 0
	if MatchTargetChain(chains, targetChain) {
		isTarget = 1
	}
	return ConnRecord{
		ID:              strings.TrimSpace(raw.ID),
		FirstSeen:       firstSeen,
		LastSeen:        nowISO,
		ClosedAt:        nil,
		StartTime:       strings.TrimSpace(raw.Start),
		AppName:         NormalizeAppName(proc, procPath),
		Process:         proc,
		ProcessPath:     procPath,
		Host:            strings.TrimSpace(raw.Metadata.Host),
		SniffHost:       strings.TrimSpace(raw.Metadata.SniffHost),
		EffectiveHost:   extractEffectiveHost(raw.Metadata),
		DestinationIP:   strings.TrimSpace(raw.Metadata.DestinationIP),
		DestinationPort: strings.TrimSpace(raw.Metadata.DestinationPort),
		Network:         strings.TrimSpace(raw.Metadata.Network),
		ConnType:        strings.TrimSpace(raw.Metadata.Type),
		ChainsJSON:      string(chainsBytes),
		ProxyGroup:      proxyGroup,
		ProxyNode:       proxyNode,
		IsTarget:        isTarget,
		Rule:            strings.TrimSpace(raw.Rule),
		RulePayload:     strings.TrimSpace(raw.RulePayload),
		UploadBytes:     up,
		DownloadBytes:   down,
		TotalBytes:      up + down,
	}
}

type Collector struct {
	store  *Store
	cfg    *core.ConfigStore
	client *MihomoClient

	mu                 sync.Mutex
	activeCache        map[string]ConnRecord
	pendingConns       map[string]ConnRecord
	pendingBuckets     map[BucketKey]*BucketDelta
	pendingMinutes     map[MinuteBucketKey]*MinuteBucketDelta
	pendingClosed      map[string]string
	pendingAudit       map[AuditBucketKey]*AuditBucketDelta
	auditStateDirty    bool
	lastAuditIdentity  string
	lastAuditTS        float64
	lastUploadTotal    int64
	lastDownloadTotal  int64
	recentGaps         []GapEvent
	dailyHostsDate     string
	dailyHosts         map[string]struct{}
	maxDailyHosts      int
	collectorStartTime time.Time
	mihomoVersion      string
	liveSnapshot       Heartbeat

	cancel context.CancelFunc
	done   chan struct{}
}

func NewCollector(store *Store, cfg *core.ConfigStore, client *MihomoClient) *Collector {
	if client == nil {
		client = NewMihomoClient(4 * time.Second)
	}
	c := &Collector{
		store:              store,
		cfg:                cfg,
		client:             client,
		activeCache:        make(map[string]ConnRecord),
		pendingConns:       make(map[string]ConnRecord),
		pendingBuckets:     make(map[BucketKey]*BucketDelta),
		pendingMinutes:     make(map[MinuteBucketKey]*MinuteBucketDelta),
		pendingClosed:      make(map[string]string),
		pendingAudit:       make(map[AuditBucketKey]*AuditBucketDelta),
		dailyHosts:         make(map[string]struct{}),
		maxDailyHosts:      MaxDailyUniqueHosts,
		collectorStartTime: time.Now(),
	}
	if open, err := store.LoadOpenConnections(); err == nil {
		for _, r := range open {
			c.activeCache[r.ID] = r
		}
	}
	if st, ok := store.GetAuditState(); ok {
		c.lastAuditIdentity = st.SocketIdentity
		c.lastAuditTS = st.LastPollTS
		c.lastUploadTotal = st.LastUploadTotal
		c.lastDownloadTotal = st.LastDownloadTotal
		c.recentGaps = st.RecentGaps
	}
	return c
}

func (c *Collector) LiveStatus() Heartbeat {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.liveSnapshot
}

func (c *Collector) capBucketHost(bucketDate, host string) string {
	if host == "" || host == OverflowHostLabel {
		return host
	}
	if c.dailyHostsDate != bucketDate {
		c.dailyHostsDate = bucketDate
		if existing, err := c.store.GetHostsForDate(bucketDate); err == nil {
			c.dailyHosts = existing
		} else {
			c.dailyHosts = make(map[string]struct{})
		}
	}
	if _, ok := c.dailyHosts[host]; ok {
		return host
	}
	if len(c.dailyHosts) >= c.maxDailyHosts {
		return OverflowHostLabel
	}
	c.dailyHosts[host] = struct{}{}
	return host
}

func (c *Collector) ProcessSnapshot(
	payload ConnectionsResp,
	targetChain string,
	now time.Time,
	socketIdentity string,
	pollIntervalSec float64,
) (int, int) {
	if now.IsZero() {
		now = time.Now()
	}
	nowISO := now.Format(time.RFC3339Nano)
	nowTS := float64(now.UnixNano()) / 1e9
	bucketHour := now.Format("2006-01-02 15:00:00")
	bucketMinute := now.Format("2006-01-02 15:04")
	bucketDate := now.Format("2006-01-02")

	hasTotals := payload.UploadTotal != nil || payload.DownloadTotal != nil
	var uploadTotal, downloadTotal int64
	if payload.UploadTotal != nil && *payload.UploadTotal > 0 {
		uploadTotal = *payload.UploadTotal
	}
	if payload.DownloadTotal != nil && *payload.DownloadTotal > 0 {
		downloadTotal = *payload.DownloadTotal
	}
	if socketIdentity == "" {
		socketIdentity = c.client.SocketIdentity()
	}

	seenIDs := make(map[string]struct{}, len(payload.Connections))
	activeTargetCount := 0

	c.mu.Lock()
	defer c.mu.Unlock()

	prevTS := c.lastAuditTS
	isReset := false
	if prevTS > 0 {
		if socketIdentity != "" && c.lastAuditIdentity != "" && socketIdentity != c.lastAuditIdentity {
			isReset = true
		} else if hasTotals && (uploadTotal < c.lastUploadTotal || downloadTotal < c.lastDownloadTotal) {
			isReset = true
		}
	}

	gapThreshold := pollIntervalSec * 3.5
	if gapThreshold < 3.5 {
		gapThreshold = 3.5
	}
	isGap := !isReset && prevTS > 0 && (nowTS-prevTS) > gapThreshold
	if isReset || isGap {
		reason := "sampling_gap"
		if isReset {
			reason = "kernel_restart"
		}
		fromISO := time.Unix(0, int64(prevTS*1e9)).In(now.Location()).Format(time.RFC3339)
		c.recentGaps = append(c.recentGaps, GapEvent{From: fromISO, To: nowISO, Reason: reason})
		if len(c.recentGaps) > 20 {
			c.recentGaps = c.recentGaps[len(c.recentGaps)-20:]
		}
	}

	var kernelUpDelta, kernelDownDelta int64
	if hasTotals && prevTS > 0 && !isReset {
		if d := uploadTotal - c.lastUploadTotal; d > 0 {
			kernelUpDelta = d
		}
		if d := downloadTotal - c.lastDownloadTotal; d > 0 {
			kernelDownDelta = d
		}
	}

	var obsUpDelta, obsDownDelta int64
	for _, raw := range payload.Connections {
		cid := strings.TrimSpace(raw.ID)
		if cid == "" {
			continue
		}
		seenIDs[cid] = struct{}{}

		prev, existed := c.activeCache[cid]
		firstSeen := nowISO
		if existed {
			firstSeen = prev.FirstSeen
		}
		rec := parseConnection(raw, targetChain, nowISO, firstSeen)
		if rec.IsTarget == 1 {
			activeTargetCount++
		}

		var deltaUp, deltaDown, isNew int64
		if existed {
			if d := rec.UploadBytes - prev.UploadBytes; d > 0 {
				deltaUp = d
			}
			if d := rec.DownloadBytes - prev.DownloadBytes; d > 0 {
				deltaDown = d
			}
		} else {
			startDT, hasStart := parseISO(rec.StartTime)
			isPreexisting := false
			if isReset {
				isPreexisting = true
			} else if prevTS > 0 {
				if hasStart && float64(startDT.UnixNano())/1e9 < prevTS-1.0 {
					isPreexisting = true
				}
			} else if hasStart && startDT.Before(c.collectorStartTime.Add(-5*time.Second)) {
				isPreexisting = true
			}
			if !isPreexisting {
				deltaUp = rec.UploadBytes
				deltaDown = rec.DownloadBytes
				isNew = 1
			}
		}

		isUnderlay := rec.Rule == "" && rec.Process == "" && rec.ProcessPath == ""
		if !isUnderlay {
			obsUpDelta += deltaUp
			obsDownDelta += deltaDown
		}

		c.activeCache[cid] = rec
		delete(c.pendingClosed, cid)

		metaChanged := !existed ||
			prev.IsTarget != rec.IsTarget ||
			prev.ProxyGroup != rec.ProxyGroup ||
			prev.ProxyNode != rec.ProxyNode ||
			prev.EffectiveHost != rec.EffectiveHost ||
			prev.Rule != rec.Rule ||
			prev.RulePayload != rec.RulePayload
		if deltaUp > 0 || deltaDown > 0 || metaChanged {
			c.pendingConns[cid] = rec
		}

		if deltaUp > 0 || deltaDown > 0 || isNew > 0 {
			bHost := c.capBucketHost(bucketDate, rec.EffectiveHost)
			key := BucketKey{
				BucketHour:    bucketHour,
				BucketDate:    bucketDate,
				AppName:       rec.AppName,
				Process:       rec.Process,
				ProcessPath:   rec.ProcessPath,
				EffectiveHost: bHost,
				ProxyGroup:    rec.ProxyGroup,
				ProxyNode:     rec.ProxyNode,
				IsTarget:      rec.IsTarget,
				Rule:          rec.Rule,
				RulePayload:   rec.RulePayload,
			}
			agg, ok := c.pendingBuckets[key]
			if !ok {
				c.pendingBuckets[key] = &BucketDelta{
					Key: key, UploadBytes: deltaUp, DownloadBytes: deltaDown, ConnCount: isNew,
				}
			} else {
				agg.UploadBytes += deltaUp
				agg.DownloadBytes += deltaDown
				agg.ConnCount += isNew
			}
			if !isUnderlay && (deltaUp > 0 || deltaDown > 0) {
				mKey := MinuteBucketKey{
					BucketMinute:  bucketMinute,
					BucketDate:    bucketDate,
					AppName:       rec.AppName,
					EffectiveHost: bHost,
				}
				if ma, ok := c.pendingMinutes[mKey]; !ok {
					c.pendingMinutes[mKey] = &MinuteBucketDelta{
						Key: mKey, UploadBytes: deltaUp, DownloadBytes: deltaDown,
					}
				} else {
					ma.UploadBytes += deltaUp
					ma.DownloadBytes += deltaDown
				}
			}
		}
	}

	for cid := range c.activeCache {
		if _, ok := seenIDs[cid]; !ok {
			delete(c.activeCache, cid)
			c.pendingClosed[cid] = nowISO
		}
	}

	var resetInc, gapInc int64
	if isReset {
		resetInc = 1
	}
	if isGap {
		gapInc = 1
	}
	if kernelUpDelta > 0 || kernelDownDelta > 0 || obsUpDelta > 0 || obsDownDelta > 0 || resetInc > 0 || gapInc > 0 {
		akey := AuditBucketKey{BucketHour: bucketHour, BucketDate: bucketDate}
		a, ok := c.pendingAudit[akey]
		if !ok {
			c.pendingAudit[akey] = &AuditBucketDelta{
				Key:                   akey,
				KernelUploadBytes:     kernelUpDelta,
				KernelDownloadBytes:   kernelDownDelta,
				ObservedUploadBytes:   obsUpDelta,
				ObservedDownloadBytes: obsDownDelta,
				CoreResets:            resetInc,
				SamplingGaps:          gapInc,
			}
		} else {
			a.KernelUploadBytes += kernelUpDelta
			a.KernelDownloadBytes += kernelDownDelta
			a.ObservedUploadBytes += obsUpDelta
			a.ObservedDownloadBytes += obsDownDelta
			a.CoreResets += resetInc
			a.SamplingGaps += gapInc
		}
	}

	if socketIdentity != "" {
		c.lastAuditIdentity = socketIdentity
	}
	c.lastAuditTS = nowTS
	if hasTotals {
		c.lastUploadTotal = uploadTotal
		c.lastDownloadTotal = downloadTotal
	}
	c.auditStateDirty = true

	c.liveSnapshot = Heartbeat{
		Connected:         true,
		MihomoVersion:     c.mihomoVersion,
		Endpoint:          c.client.EndpointLabel(),
		LastPollAt:        nowISO,
		ActiveConns:       len(seenIDs),
		ActiveTargetConns: activeTargetCount,
	}
	return len(seenIDs), activeTargetCount
}

func (c *Collector) Flush(forceHeartbeat bool) error {
	c.mu.Lock()
	conns := make([]ConnRecord, 0, len(c.pendingConns))
	for _, r := range c.pendingConns {
		conns = append(conns, r)
	}
	clear(c.pendingConns)

	buckets := make([]BucketDelta, 0, len(c.pendingBuckets))
	for _, b := range c.pendingBuckets {
		buckets = append(buckets, *b)
	}
	clear(c.pendingBuckets)

	minutes := make([]MinuteBucketDelta, 0, len(c.pendingMinutes))
	for _, mb := range c.pendingMinutes {
		minutes = append(minutes, *mb)
	}
	clear(c.pendingMinutes)

	closed := make([]ClosedUpdate, 0, len(c.pendingClosed))
	for id, ts := range c.pendingClosed {
		closed = append(closed, ClosedUpdate{ID: id, ClosedAt: ts})
	}
	clear(c.pendingClosed)

	audits := make([]AuditBucketDelta, 0, len(c.pendingAudit))
	for _, a := range c.pendingAudit {
		audits = append(audits, *a)
	}
	clear(c.pendingAudit)

	var auditState *AuditState
	if c.auditStateDirty {
		gapsCopy := append([]GapEvent(nil), c.recentGaps...)
		auditState = &AuditState{
			SocketIdentity:    c.lastAuditIdentity,
			LastPollTS:        c.lastAuditTS,
			LastUploadTotal:   c.lastUploadTotal,
			LastDownloadTotal: c.lastDownloadTotal,
			RecentGaps:        gapsCopy,
		}
		c.auditStateDirty = false
	}

	var hb *Heartbeat
	if forceHeartbeat || c.liveSnapshot.LastPollAt != "" {
		snap := c.liveSnapshot
		hb = &snap
	}
	c.mu.Unlock()

	return c.store.FlushBatch(conns, buckets, closed, audits, auditState, hb, minutes...)
}

func (c *Collector) recordError(msg string) {
	if len(msg) > 300 {
		msg = msg[:300]
	}
	c.mu.Lock()
	c.liveSnapshot.Connected = false
	c.liveSnapshot.LastPollAt = time.Now().Format(time.RFC3339)
	c.liveSnapshot.ErrorMsg = msg
	snap := c.liveSnapshot
	c.mu.Unlock()
	if err := c.store.UpdateHeartbeat(snap); err != nil {
		log.Printf("clash collector: failed to write error heartbeat: %v", err)
	}
}

func (c *Collector) PollOnce(ctx context.Context) bool {
	cfg := c.cfg.Load()
	pollInterval := cfg.PollIntervalSec
	if pollInterval < 0.5 {
		pollInterval = 1.0
	}
	if c.mihomoVersion == "" || c.client.EndpointLabel() == "" {
		v, err := c.client.GetVersion(ctx, cfg)
		if err != nil {
			log.Printf("clash collector: mihomo poll error: %v", err)
			c.client.ClearEndpoint()
			c.recordError(err.Error())
			return false
		}
		c.mu.Lock()
		c.mihomoVersion = v.Version
		c.mu.Unlock()
	}
	payload, err := c.client.GetConnections(ctx, cfg)
	if err != nil {
		log.Printf("clash collector: mihomo poll error: %v", err)
		c.client.ClearEndpoint()
		c.recordError(err.Error())
		return false
	}
	c.ProcessSnapshot(payload, cfg.TargetChain, time.Now(), c.client.SocketIdentity(), pollInterval)
	return true
}

func (c *Collector) Start(parentCtx context.Context) {
	ctx, cancel := context.WithCancel(parentCtx)
	c.cancel = cancel
	c.done = make(chan struct{})

	go func() {
		defer close(c.done)
		log.Println("clash collector started")
		lastFlush := time.Now()
		lastPrune := time.Now().Add(-pruneInterval + 10*time.Second)
		backoff := 2 * time.Second

		for {
			cfg := c.cfg.Load()
			pollDur := time.Duration(cfg.PollIntervalSec * float64(time.Second))
			if pollDur < 500*time.Millisecond {
				pollDur = time.Second
			}
			flushDur := time.Duration(cfg.FlushIntervalSec * float64(time.Second))
			if flushDur < time.Second {
				flushDur = 3 * time.Second
			}

			ok := c.PollOnce(ctx)
			now := time.Now()
			if ok {
				backoff = 2 * time.Second
				if now.Sub(lastFlush) >= flushDur {
					if err := c.Flush(false); err != nil {
						log.Printf("clash collector: flush failed: %v", err)
					}
					lastFlush = now
				}
			}
			if now.Sub(lastPrune) >= pruneInterval {
				res, err := c.store.MaintainStorage(cfg.ConnectionRetentionDays, false)
				if err != nil {
					log.Printf("clash collector: storage maintenance failed: %v", err)
				} else if res.PrunedConnections > 0 || res.PrunedMinuteBuckets > 0 || res.RolledUpBucketRows > 0 || res.Compacted {
					if res.Compacted {
						log.Printf(
							"clash collector: storage maintenance pruned %d conns, %d minute buckets, rolled up %d rows (%d days), compacted %.1f MB -> %.1f MB",
							res.PrunedConnections, res.PrunedMinuteBuckets, res.RolledUpBucketRows, res.RolledUpDays,
							float64(res.BeforeBytes)/(1024*1024), float64(res.AfterBytes)/(1024*1024),
						)
					} else {
						log.Printf(
							"clash collector: storage maintenance pruned %d conns, %d minute buckets, rolled up %d rows (%d days)",
							res.PrunedConnections, res.PrunedMinuteBuckets, res.RolledUpBucketRows, res.RolledUpDays,
						)
					}
				}
				lastPrune = now
			}

			wait := pollDur
			if !ok {
				wait = backoff
				if backoff < 5*time.Second {
					backoff += time.Second
				}
			}
			select {
			case <-ctx.Done():
				_ = c.Flush(true)
				log.Println("clash collector stopped")
				return
			case <-time.After(wait):
			}
		}
	}()
}

func (c *Collector) Stop() {
	if c.cancel != nil {
		c.cancel()
	}
	if c.done != nil {
		<-c.done
	}
}
