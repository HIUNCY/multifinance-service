package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hiuncy/multifinance-service/internal/config"
	httpdelivery "github.com/hiuncy/multifinance-service/internal/delivery/http"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/handler"
	"github.com/hiuncy/multifinance-service/internal/pkg/crypto"
	"github.com/hiuncy/multifinance-service/internal/pkg/jwt"
	"github.com/hiuncy/multifinance-service/internal/pkg/logger"
	"github.com/hiuncy/multifinance-service/internal/pkg/metrics"
	"github.com/hiuncy/multifinance-service/internal/pkg/storage"
	mysqlrepo "github.com/hiuncy/multifinance-service/internal/repository/mysql"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

const gracefulShutdownTimeout = 15 * time.Second

// @title           PT XYZ Multifinance Service API
// @version         1.2.0
// @description     Backend REST API untuk sistem pembiayaan konsumen PT XYZ Multifinance (White Goods, Motor, Mobil).
// @description     Mendukung limit kredit lintas tenor (`available(t) = max(0, limit(t) - total_used_limit)`), pemotongan OTR-only, pembayaran cicilan sekuensial dengan pemulihan limit pro-rata atomik, locking ACID (`SELECT ... FOR UPDATE`), `Idempotency-Key`, RBAC multi-role (`CUSTOMER`, `PARTNER`, `ADMIN`), dan kontrol keamanan OWASP Top 10.
// @description
// @description     **Akun Demo Seed (`sql/schema_and_seed.sql`):**
// @description     - `CUSTOMER` (Budi, id=1): `budi@example.com` / `Budi@123456`
// @description     - `CUSTOMER` (Annisa, id=2): `annisa@example.com` / `Annisa@123456`
// @description     - `PARTNER`: `partner.dealer@xyzmultifinance.co.id` / `Partner@123456`
// @description     - `ADMIN`: `admin@xyzmultifinance.co.id` / `Admin@123456`
// @BasePath        /
// @schemes         http https
//
// @securityDefinitions.apikey BearerAuth
// @in                         header
// @name                       Authorization
// @description                Masukkan token JWT dengan format: `Bearer <access_token>` (diperoleh dari POST /api/v1/auth/login)
func main() {
	cfg, err := config.Load()
	if err != nil {
		fallbackLog := logger.New("development")
		fallbackLog.Error("failed to load configuration", slog.String("error", err.Error()))
		os.Exit(1)
	}

	log := logger.New(cfg.App.Env)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Infrastructure & security primitives
	db, err := mysqlrepo.NewDB(ctx, cfg.Database)
	if err != nil {
		log.Error("failed to connect to MySQL database", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Error("failed to close MySQL connection pool", slog.String("error", closeErr.Error()))
		}
	}()

	passwordHasher, err := crypto.NewBcryptHasher(cfg.Auth.BcryptCost)
	if err != nil {
		log.Error("failed to initialize password hasher", slog.String("error", err.Error()))
		os.Exit(1)
	}

	piiCipher, err := crypto.NewPIICipher(cfg.Security.PIIEncryptionKey, cfg.Security.PIIHMACKey)
	if err != nil {
		log.Error("failed to initialize PII cipher", slog.String("error", err.Error()))
		os.Exit(1)
	}

	jwtManager, err := jwt.NewManager(
		cfg.Auth.JWTSecret,
		cfg.Auth.JWTIssuer,
		time.Duration(cfg.Auth.JWTExpirationHours)*time.Hour,
	)
	if err != nil {
		log.Error("failed to initialize JWT manager", slog.String("error", err.Error()))
		os.Exit(1)
	}

	fileStorage, err := storage.NewLocalStorage(cfg.Storage.LocalDir, cfg.Storage.MaxUploadSizeBytes())
	if err != nil {
		log.Error("failed to initialize local document storage", slog.String("error", err.Error()))
		os.Exit(1)
	}

	appMetrics := metrics.New()

	// Repositories
	txManager := mysqlrepo.NewTxManager(db)
	userRepo := mysqlrepo.NewUserRepository(db)
	customerRepo := mysqlrepo.NewCustomerRepository(db)
	limitRepo := mysqlrepo.NewLimitRepository(db)
	txRepo := mysqlrepo.NewTransactionRepository(db)
	installmentRepo := mysqlrepo.NewInstallmentRepository(db)

	// Usecases
	authUC := usecase.NewAuthUsecase(userRepo, txManager, passwordHasher, piiCipher, jwtManager, log)
	customerUC := usecase.NewCustomerUsecase(customerRepo, limitRepo, txManager, piiCipher, fileStorage, log)
	txUC := usecase.NewTransactionUsecase(customerRepo, limitRepo, txRepo, txManager, appMetrics, log)
	installmentUC := usecase.NewInstallmentUsecase(customerRepo, txRepo, installmentRepo, txManager, appMetrics, log)

	// HTTP Delivery
	router := httpdelivery.NewRouter(httpdelivery.RouterDeps{
		Config:             cfg,
		Logger:             log,
		Metrics:            appMetrics,
		TokenVerifier:      jwtManager,
		HealthHandler:      handler.NewHealthHandler(db),
		AuthHandler:        handler.NewAuthHandler(authUC),
		CustomerHandler:    handler.NewCustomerHandler(customerUC),
		TransactionHandler: handler.NewTransactionHandler(txUC),
		InstallmentHandler: handler.NewInstallmentHandler(installmentUC),
	})

	srv := &http.Server{
		Addr:              ":" + cfg.App.Port,
		Handler:           router,
		ReadHeaderTimeout: cfg.App.ReadHeaderTimeout,
		ReadTimeout:       cfg.App.ReadTimeout,
		WriteTimeout:      cfg.App.WriteTimeout,
		IdleTimeout:       cfg.App.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("starting HTTP server", slog.String("addr", srv.Addr))
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			log.Error("HTTP server terminated unexpectedly", slog.String("error", serveErr.Error()))
			os.Exit(1)
		}
	case <-ctx.Done():
		log.Info("shutdown signal received, draining active connections")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), gracefulShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", slog.String("error", err.Error()))
		os.Exit(1)
	}

	log.Info("HTTP server stopped cleanly")
}
