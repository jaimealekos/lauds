// Relectura del catálogo, salud y pregeneración de miniaturas.
package biblioteca

import (
	"context"
	"errors"
	"fmt"
	"time"

	"lauds/common/model"
	"lauds/modules/biblioteca/health"
)

// Refresh lee Plex, sustituye el catálogo y publica el evento de catálogo.
func (m *Module) Refresh(ctx context.Context) error {
	if !m.beginRefresh(false) {
		return ErrBusy
	}
	return m.runRefresh(ctx)
}

// RefreshInBackground lanza una relectura en segundo plano si no hay otra.
func (m *Module) RefreshInBackground() bool {
	return m.startBackgroundRefresh()
}

func (m *Module) rootContext() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rootCtx != nil {
		return m.rootCtx
	}
	return context.Background()
}

func (m *Module) beginRefresh(background bool) bool {
	m.mu.Lock()
	root := m.rootCtx
	if root == nil {
		root = context.Background()
	}
	if m.refreshing || m.closing || root.Err() != nil {
		m.mu.Unlock()
		return false
	}
	m.refreshing = true
	m.lastStarted = time.Now()
	if background {
		m.bgWG.Add(1)
	}
	prevCancel := m.pregenCancel
	m.pregenCancel = nil
	m.pregenSeq++
	m.pregenerating = false
	m.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	return true
}

func (m *Module) runRefresh(ctx context.Context) (err error) {
	start := time.Now()
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("hubo un pánico en la lectura de Plex: %v", rec)
			m.finishRefreshError(start, err)
			m.relaunchPregenAfterError()
		}
	}()
	snap, err := m.read(ctx)
	if err != nil {
		m.finishRefreshError(start, err)
		m.relaunchPregenAfterError()
		return err
	}
	if snap == nil {
		err := errors.New("la lectura de Plex devolvió un snapshot nulo")
		m.finishRefreshError(start, err)
		m.relaunchPregenAfterError()
		return err
	}
	healthOpts := m.healthOpts()
	healthReport := health.Analyze(snap, healthOpts)
	prevHealthCancel := m.applySnapshot(snap, healthReport, start)
	if prevHealthCancel != nil {
		prevHealthCancel()
	}
	if m.images != nil {
		m.launchPregen(snap)
	}
	if m.checkFiles {
		m.launchHealthCheck(snap, healthReport, healthOpts)
	}
	return nil
}

// applySnapshot actualiza portadas, paquetes, catálogo y salud en una sola
// sección bajo applyMu.
func (m *Module) applySnapshot(snap *model.Snapshot, healthReport *health.Report, start time.Time) context.CancelFunc {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	if m.images != nil {
		m.images.Update(snap)
	}
	if m.sync != nil {
		m.sync.Rebuild(snap, m.imageInfo(), healthReport)
	}
	finish := time.Now()
	m.mu.Lock()
	prevHealthCancel := m.healthCancel
	m.healthCancel = nil
	m.healthSeq++
	m.checkingFiles = false
	m.catalog.Replace(snap)
	m.gen++
	m.healthSnap = snap
	m.healthReport = healthReport
	m.refreshing = false
	m.lastFinished = finish
	m.lastDurationMs = finish.Sub(start).Milliseconds()
	m.lastError = ""
	m.mu.Unlock()
	if m.host != nil {
		m.host.Publish("catalog.published", map[string]any{"read_at": snap.ReadAt})
	}
	return prevHealthCancel
}

func (m *Module) relaunchPregenAfterError() {
	if m.images == nil {
		return
	}
	snap := m.catalog.Snapshot()
	if snap == nil {
		return
	}
	m.launchPregen(snap)
}

func (m *Module) launchPregen(snap *model.Snapshot) {
	rootCtx := m.rootContext()
	ctx, cancel := context.WithCancel(rootCtx)
	done := make(chan struct{})
	m.mu.Lock()
	if m.closing || rootCtx.Err() != nil {
		m.mu.Unlock()
		cancel()
		return
	}
	prevCancel := m.pregenCancel
	prevDone := m.pregenDone
	m.pregenSeq++
	seq := m.pregenSeq
	m.pregenCancel = cancel
	m.pregenDone = done
	m.pregenerating = true
	m.bgWG.Add(1)
	m.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	go func() {
		defer m.bgWG.Done()
		defer close(done)
		defer cancel()
		if prevDone != nil {
			<-prevDone
		}
		if ctx.Err() != nil {
			m.finishPregen(seq)
			return
		}
		newColors, availabilityChanged, err := m.images.Pregenerate(ctx)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				m.logger.Printf("biblioteca: pregeneración de miniaturas fallida: %v", err)
			}
		} else if (newColors > 0 || availabilityChanged) && m.sync != nil && ctx.Err() == nil {
			m.rebuildAfterPregen(snap, seq)
		}
		m.finishPregen(seq)
	}()
}

func (m *Module) rebuildAfterPregen(snap *model.Snapshot, seq uint64) {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.Lock()
	current := m.pregenSeq == seq
	healthReport := m.healthReport
	m.mu.Unlock()
	if current && m.sync != nil {
		m.sync.Rebuild(snap, m.imageInfo(), healthReport)
	}
}

func (m *Module) finishPregen(seq uint64) {
	m.mu.Lock()
	if m.pregenSeq == seq {
		m.pregenerating = false
		m.pregenCancel = nil
	}
	m.mu.Unlock()
}

func (m *Module) finishRefreshError(start time.Time, err error) {
	finish := time.Now()
	m.mu.Lock()
	m.refreshing = false
	m.lastFinished = finish
	m.lastDurationMs = finish.Sub(start).Milliseconds()
	m.lastError = err.Error()
	m.mu.Unlock()
}

func (m *Module) launchHealthCheck(snap *model.Snapshot, base *health.Report, opts health.Options) {
	rootCtx := m.rootContext()
	ctx, cancel := context.WithCancel(rootCtx)
	done := make(chan struct{})
	m.mu.Lock()
	if m.closing || rootCtx.Err() != nil {
		m.mu.Unlock()
		cancel()
		return
	}
	prevCancel := m.healthCancel
	prevDone := m.healthDone
	m.healthSeq++
	seq := m.healthSeq
	m.healthCancel = cancel
	m.healthDone = done
	m.checkingFiles = true
	m.bgWG.Add(1)
	m.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	go func() {
		defer m.bgWG.Done()
		defer close(done)
		defer cancel()
		if prevDone != nil {
			<-prevDone
		}
		if ctx.Err() != nil {
			m.finishHealthCheck(seq)
			return
		}
		report, err := health.AnalyzeFiles(ctx, snap, base, m.healthFS, opts)
		if err != nil {
			if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				m.logger.Printf("biblioteca: comprobación de disco fallida: %v", err)
			}
			m.finishHealthCheck(seq)
			return
		}
		if ctx.Err() != nil {
			m.finishHealthCheck(seq)
			return
		}
		m.applyDiskHealth(snap, report, seq, ctx)
		m.finishHealthCheck(seq)
	}()
}

func (m *Module) applyDiskHealth(snap *model.Snapshot, report *health.Report, seq uint64, ctx context.Context) {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.Lock()
	current := m.healthSeq == seq && ctx.Err() == nil
	if current {
		m.healthSnap = snap
		m.healthReport = report
	}
	m.mu.Unlock()
	if current && m.sync != nil {
		m.sync.Rebuild(snap, m.imageInfo(), report)
	}
}

func (m *Module) finishHealthCheck(seq uint64) {
	m.mu.Lock()
	if m.healthSeq == seq {
		m.checkingFiles = false
		m.healthCancel = nil
	}
	m.mu.Unlock()
}

func (m *Module) applyHealthReport(snap *model.Snapshot, report *health.Report, opts health.Options, launchCheck bool) {
	if !m.publishHealthReport(snap, report) {
		m.logger.Printf("biblioteca: se descarta el informe de salud de una instantánea que ya no está vigente")
		return
	}
	if launchCheck && m.checkFiles {
		m.launchHealthCheck(snap, report, opts)
	}
}

func (m *Module) publishHealthReport(snap *model.Snapshot, report *health.Report) bool {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.Lock()
	if m.catalog.Snapshot() != snap {
		m.mu.Unlock()
		return false
	}
	cancel := m.healthCancel
	m.healthCancel = nil
	m.healthSeq++
	m.checkingFiles = false
	m.healthSnap = snap
	m.healthReport = report
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if m.sync != nil {
		m.sync.Rebuild(snap, m.imageInfo(), report)
	}
	return true
}

func (m *Module) reanalyzeAfterRemoval(snap *model.Snapshot) {
	opts := m.healthOpts()
	report := health.Analyze(snap, opts)
	m.applyHealthReport(snap, report, opts, true)
	m.mu.Lock()
	m.gen++
	m.mu.Unlock()
}

func (m *Module) startBackgroundRefresh() bool {
	if !m.beginRefresh(true) {
		return false
	}
	rootCtx := m.rootContext()
	go func() {
		defer m.bgWG.Done()
		if err := m.runRefresh(rootCtx); err != nil && !errors.Is(err, context.Canceled) {
			m.logger.Printf("biblioteca: lectura de Plex fallida: %v", err)
		}
	}()
	return true
}
