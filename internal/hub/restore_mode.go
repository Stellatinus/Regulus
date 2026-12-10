package hub

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"time"

	"github.com/CodexCircle/Regulus/internal/backup"
	"github.com/CodexCircle/Regulus/internal/config"
)

// RestoreMode applies a restore staged from the dashboard (#651,
// docs/backup.md "Restore from the dashboard: design"). It runs before the hub
// opens its database, at every start and after Serve returned ErrRestart,
// holding the lock of the data directory, so nothing serves while it works.
// It returns at once when nothing is staged. A failure is not an error of the
// start: the restore puts the previous data back, the result is recorded when
// the hub starts, and the hub runs on.
func RestoreMode(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if !backup.Pending(cfg.DataDir) {
		return nil
	}
	release, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	defer release()
	log.Warn("restore mode: restoring the backup asked for from the dashboard")
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	res, err := backup.ApplyPending(ctx, cfg.Storage(), time.Now())
	switch {
	case res == nil && err != nil:
		return err
	case res == nil:
		return nil
	case res.Outcome == backup.OutcomeRestored:
		log.Warn("restore mode: the backup was restored", "file", res.File, "made", res.BackupCreatedAt, "previous_data", res.PreviousData, "previous_schema", res.PreviousSchema)
	default:
		log.Error("restore mode: the backup was not restored; the hub starts on its previous data", "file", res.File, "reason", res.Reason, "err", err, "previous_data", res.PreviousData)
	}
	return nil
}

// RunWithRestore runs the hub until ctx ends: the restore mode, then New and
// Serve on a listener from listen, and again after a restore asked for from
// the dashboard stopped it (ErrRestart). The process, and so its PID under
// systemd, stays the same: the hub never needs a privilege to restart itself.
// started, when not nil, is called with each hub once it was made.
func RunWithRestore(ctx context.Context, cfg config.Config, log *slog.Logger, ui fs.FS, listen func() (net.Listener, error), started func(*Hub), opts ...Option) error {
	for {
		if err := RestoreMode(ctx, cfg, log); err != nil {
			log.Error("restore mode", "err", err)
		}
		h, err := New(ctx, cfg, log, ui, opts...)
		if err != nil {
			return err
		}
		if started != nil {
			started(h)
		}
		ln, err := listen()
		if err != nil {
			_ = h.Close()
			return err
		}
		err = h.Serve(ctx, ln)
		if cerr := h.Close(); cerr != nil {
			log.Error("closing hub", "err", cerr)
		}
		if errors.Is(err, ErrRestart) && ctx.Err() == nil {
			log.Info("starting the hub again after the restore mode")
			continue
		}
		return err
	}
}
