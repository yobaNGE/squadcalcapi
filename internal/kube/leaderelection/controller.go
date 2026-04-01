package leaderelection

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/leaderelection"
	"k8s.io/client-go/tools/leaderelection/resourcelock"

	"squadcalcapi/internal/config"
)

type Lifecycle interface {
	Start(context.Context) error
	Stop(context.Context) error
}

type Controller struct {
	cfg         config.LeaderElectionConfig
	logger      *slog.Logger
	lifecycle   Lifecycle
	leaderGauge gauge
	isLeader    atomic.Bool
}

type gauge interface {
	Set(float64)
}

func New(cfg config.LeaderElectionConfig, logger *slog.Logger, lifecycle Lifecycle, leaderGauge gauge) *Controller {
	return &Controller{
		cfg:         cfg,
		logger:      logger,
		lifecycle:   lifecycle,
		leaderGauge: leaderGauge,
	}
}

func (c *Controller) Run(ctx context.Context) error {
	if !c.cfg.Enabled {
		c.logger.Info("leader election disabled, acting as leader")
		c.isLeader.Store(true)
		c.setLeaderGauge(true)
		if err := c.lifecycle.Start(ctx); err != nil {
			return err
		}
		<-ctx.Done()
		c.setLeaderGauge(false)
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return c.lifecycle.Stop(stopCtx)
	}

	inClusterConfig, err := rest.InClusterConfig()
	if err != nil {
		return err
	}

	clientset, err := kubernetes.NewForConfig(inClusterConfig)
	if err != nil {
		return err
	}

	lock, err := resourcelock.New(
		resourcelock.LeasesResourceLock,
		c.cfg.LeaseNamespace,
		c.cfg.LeaseName,
		clientset.CoreV1(),
		clientset.CoordinationV1(),
		resourcelock.ResourceLockConfig{
			Identity: c.cfg.Identity,
		},
	)
	if err != nil {
		return err
	}

	elector, err := leaderelection.NewLeaderElector(leaderelection.LeaderElectionConfig{
		Lock:            lock,
		LeaseDuration:   c.cfg.LeaseDuration,
		RenewDeadline:   c.cfg.RenewDeadline,
		RetryPeriod:     c.cfg.RetryPeriod,
		ReleaseOnCancel: true,
		Name:            c.cfg.LeaseName,
		Callbacks: leaderelection.LeaderCallbacks{
			OnStartedLeading: func(leadershipCtx context.Context) {
				c.logger.Info("leadership acquired", slog.String("leader_identity", c.cfg.Identity))
				c.isLeader.Store(true)
				c.setLeaderGauge(true)
				if err := c.lifecycle.Start(leadershipCtx); err != nil {
					c.logger.Error("failed to start leader lifecycle", slog.Any("error", err))
				}
			},
			OnStoppedLeading: func() {
				c.logger.Warn("leadership lost", slog.String("leader_identity", c.cfg.Identity))
				c.isLeader.Store(false)
				c.setLeaderGauge(false)
				stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := c.lifecycle.Stop(stopCtx); err != nil {
					c.logger.Error("failed to stop leader lifecycle", slog.Any("error", err))
				}
			},
			OnNewLeader: func(identity string) {
				c.logger.Info("new leader observed", slog.String("leader_identity", identity))
			},
		},
	})
	if err != nil {
		return err
	}

	elector.Run(ctx)
	return nil
}

func (c *Controller) IsLeader() bool {
	return c.isLeader.Load()
}

func (c *Controller) setLeaderGauge(isLeader bool) {
	if c.leaderGauge == nil {
		return
	}
	if isLeader {
		c.leaderGauge.Set(1)
		return
	}
	c.leaderGauge.Set(0)
}
