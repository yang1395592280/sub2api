package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTokenRentalGroupRoleMigration(t *testing.T) {
	raw, err := FS.ReadFile("266_allow_token_rental_group_role.sql")
	require.NoError(t, err)
	sql := strings.ToLower(string(raw))

	require.Contains(t, sql, "drop constraint if exists chk_groups_group_role")
	require.Contains(t, sql, "add constraint chk_groups_group_role")
	require.Contains(t, sql, "check (group_role in ('standard', 'self_hosted_pool', 'token_rental'))")
}
