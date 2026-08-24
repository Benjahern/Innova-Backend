package main

import (
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"turno-papa/internal/models"
	"turno-papa/internal/repository"
)

const (
	initialAdminEmail = "admin@turno.cl"
	initialAdminName  = "Administrador"
)

// seedInitialSuperAdmin creates the first super-admin account on a fresh
// database. It never overwrites an existing admin_users row, and it never
// falls back to a default password: INITIAL_ADMIN_PASSWORD must be set via
// the environment, or startup fails with a clear message instead of
// silently using (or worse, hardcoding) a known password.
func seedInitialSuperAdmin(adminUserRepo repository.AdminUserRepository) error {
	_, err := adminUserRepo.GetByEmail(initialAdminEmail)
	if err == nil {
		// Already seeded on a previous startup, or created/rotated by hand.
		// Never touch an existing admin_users row here.
		log.Printf("Super-admin %q already exists, skipping initial seed", initialAdminEmail)
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check existing super-admin: %w", err)
	}

	password := os.Getenv("INITIAL_ADMIN_PASSWORD")
	if password == "" {
		return fmt.Errorf(
			"INITIAL_ADMIN_PASSWORD is not set: no super-admin exists yet and no default password will be used; " +
				"set INITIAL_ADMIN_PASSWORD to a strong password and restart",
		)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash initial admin password: %w", err)
	}

	admin := &models.AdminUser{
		AdminID:  uuid.New().String(),
		Email:    initialAdminEmail,
		Password: string(hash),
		Name:     initialAdminName,
	}
	if err := adminUserRepo.Create(admin); err != nil {
		return fmt.Errorf("create initial super-admin: %w", err)
	}
	log.Printf("Seeded initial super-admin %q", initialAdminEmail)
	return nil
}
