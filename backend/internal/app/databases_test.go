package app

import (
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/spf13/viper"
)

// renamedAdminRepo has one user, who no longer goes by the default username.
// Any call other than these two panics on the nil embedded interface.
type renamedAdminRepo struct{ users.Repository }

func (renamedAdminRepo) GetCount() (int64, error)    { return 1, nil }
func (renamedAdminRepo) Exists(string) (bool, error) { return false, nil }

func TestDefaultSuperuserDoesNotComeBack(t *testing.T) {
	viper.Set("auth.superuser.create_on_startup", true)
	viper.Set("auth.superuser.username", "admin")
	t.Cleanup(viper.Reset)
	t.Cleanup(users.ReplaceGlobals(renamedAdminRepo{}))

	createSuperUser()
}
