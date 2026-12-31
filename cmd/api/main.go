package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	appbudgets "rdmm404/voltr-finance/internal/app/budgets"
	appcash "rdmm404/voltr-finance/internal/app/cash"
	appcategories "rdmm404/voltr-finance/internal/app/categories"
	apphouseholds "rdmm404/voltr-finance/internal/app/households"
	appplan "rdmm404/voltr-finance/internal/app/plan"
	apptransactions "rdmm404/voltr-finance/internal/app/transactions"
	appusers "rdmm404/voltr-finance/internal/app/users"
	"rdmm404/voltr-finance/internal/database"
	"rdmm404/voltr-finance/internal/database/sqlc"
	"rdmm404/voltr-finance/internal/httpapi"
	budgetpostgres "rdmm404/voltr-finance/internal/postgres/budgets"
	cashpostgres "rdmm404/voltr-finance/internal/postgres/cash"
	categorypostgres "rdmm404/voltr-finance/internal/postgres/categories"
	householdpostgres "rdmm404/voltr-finance/internal/postgres/households"
	planpostgres "rdmm404/voltr-finance/internal/postgres/plan"
	transactionpostgres "rdmm404/voltr-finance/internal/postgres/transactions"
	userpostgres "rdmm404/voltr-finance/internal/postgres/users"
	"rdmm404/voltr-finance/internal/server"
	"rdmm404/voltr-finance/internal/webui"
)

type config struct {
	API      httpapi.Config
	UI       webui.Config
	Database database.Config
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, loadConfig()); err != nil {
		slog.Error("API server stopped", "error", err)
		os.Exit(1)
	}
}

func loadConfig() config {
	return config{
		API: httpapi.Config{Address: env("VOLTR_API_ADDRESS", ":8080"), APIKey: os.Getenv("VOLTR_API_KEY")},
		UI:  webui.Config{DefaultUserID: int64(envInt("VOLTR_UI_DEFAULT_USER_ID", 0)), DefaultHouseholdID: int64(envInt("VOLTR_UI_DEFAULT_HOUSEHOLD_ID", 0))},
		Database: database.Config{
			User: os.Getenv("DB_USER"), Password: os.Getenv("DB_PASSWORD"), Host: os.Getenv("DB_HOST"),
			Port: uint16(envInt("DB_PORT", 5432)), Name: os.Getenv("DB_NAME"),
			MaxPoolSize: int32(envInt("DB_POOL_SIZE", 5)), MinPoolSize: int32(envInt("DB_MIN_POOL_SIZE", 0)),
		},
	}
}

func (c config) Validate() error {
	return errors.Join(c.API.Validate(), c.UI.Validate(), c.Database.Validate())
}

func run(ctx context.Context, cfg config) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate configuration: %w", err)
	}
	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("open database pool: %w", err)
	}
	defer pool.Close()

	queries := sqlc.New(pool)
	userService := appusers.NewService(userpostgres.NewRepository(queries))
	categoryService := appcategories.NewService(categorypostgres.NewRepository(queries))
	householdService := apphouseholds.NewService(householdpostgres.NewRepository(queries))
	cashService := appcash.NewService(cashpostgres.NewRepository(pool), time.Now)
	transactionService := apptransactions.NewService(
		transactionpostgres.NewRepository(pool),
		identityResolver{users: userService},
		categoryResolver{categories: categoryService},
		accountKeeper{cashService},
	)
	budgetService := appbudgets.NewService(budgetpostgres.NewRepository(pool))
	planService := appplan.NewService(planpostgres.NewRepository(pool), time.Now)

	httpServer, err := server.New(cfg.API, cfg.UI, transactionService, userService, householdService, categoryService, budgetService, cashService, planService)
	if err != nil {
		return fmt.Errorf("configure HTTP server: %w", err)
	}

	go saveMonthly(ctx, planService)

	result := make(chan error, 1)
	go func() {
		slog.Info("API server listening", "address", httpServer.Addr)
		result <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownContext); err != nil {
			return fmt.Errorf("shut down HTTP server: %w", err)
		}
		err := <-result
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

// saveMonthly keeps one forecast a month to compare later ones with. Asking often
// costs one small query a user, and a failure is only tried again.
func saveMonthly(ctx context.Context, plans *appplan.Service) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		saved, err := plans.SaveMonthly(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			slog.Error("save monthly forecasts", "error", err)
		case saved > 0:
			slog.Info("saved monthly forecasts", "count", saved)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// accountKeeper lets transactions name accounts, which the cash side owns.
type accountKeeper struct{ *appcash.Service }

func (k accountKeeper) ResolveAccountID(ctx context.Context, userID int64, selector apptransactions.AccountSelector) (int64, error) {
	var ref appcash.Ref
	if selector.ID != nil {
		ref.ID = *selector.ID
	}
	if selector.Name != nil {
		ref.Name = *selector.Name
	}
	account, err := k.ResolveAccount(ctx, userID, ref)
	return account.ID, err
}

type identityResolver struct{ users *appusers.Service }

func (r identityResolver) ResolveUserID(ctx context.Context, selector apptransactions.IdentitySelector) (int64, error) {
	user, err := r.users.Resolve(ctx, appusers.Selector{
		UserID: selector.UserID, DiscordID: selector.DiscordID, TelegramID: selector.TelegramID,
		PhoneNumber: selector.PhoneNumber, WhatsAppID: selector.WhatsAppID,
	})
	return user.ID, err
}

type categoryResolver struct{ categories *appcategories.Service }

func (r categoryResolver) ResolveActiveCategoryID(ctx context.Context, id *int64, code *string) (*int64, error) {
	if id == nil && code == nil {
		return nil, nil
	}
	category, err := r.categories.ResolveActive(ctx, id, code)
	if err != nil {
		return nil, err
	}
	return &category.ID, nil
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return parsed
}
