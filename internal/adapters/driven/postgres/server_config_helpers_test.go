package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// The other repositories of the package reach server_config through the
// helpers of server_config_repo.go alone, and those refuse a declared secret:
// a secret is never read, nor written in clear, by direct SQL.
func TestServerConfigHelpersRefuseDeclaredSecrets(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	key := shared.RegisterSecretKey("test.guarded_secret")
	_, err := db.ExecContext(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ($1, 'evey:enc:v1:x:y', NOW())`, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := postgres.ConfigValue(ctx, db, key); !errors.Is(err, shared.ErrSecretRead) {
		t.Fatalf("configValue read a secret: %v", err)
	}
	for name, write := range map[string]func() error{
		"put":         func() error { return postgres.PutConfigValue(ctx, db, key, "clear") },
		"putIfAbsent": func() error { return postgres.PutConfigValueIfAbsent(ctx, db, key, "clear") },
		"delete":      func() error { return postgres.DeleteConfigValue(ctx, db, key) },
	} {
		if err := write(); !errors.Is(err, shared.ErrSecretRead) {
			t.Fatalf("%s touched a secret: %v", name, err)
		}
	}
	// An ordinary setting goes through.
	if err := postgres.PutConfigValue(ctx, db, "test.plain_key", "v"); err != nil {
		t.Fatal(err)
	}
	if v, found, err := postgres.ConfigValue(ctx, db, "test.plain_key"); err != nil || !found || v != "v" {
		t.Fatalf("setting read %q %v %v", v, found, err)
	}
}
