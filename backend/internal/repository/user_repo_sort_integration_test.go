//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *UserRepoSuite) mustInsertUsageLog(userID int64, createdAt time.Time) {
	s.T().Helper()

	account := mustCreateAccount(s.T(), s.client, &service.Account{Name: "usage-log-account"})
	apiKey := mustCreateApiKey(s.T(), s.client, &service.APIKey{UserID: userID})

	_, err := integrationDB.ExecContext(
		s.ctx,
		`INSERT INTO usage_logs (user_id, api_key_id, account_id, model, input_tokens, output_tokens, total_cost, actual_cost, created_at)
		 VALUES ($1, $2, $3, 'gpt-test', 1, 1, 0.01, 0.01, $4)`,
		userID,
		apiKey.ID,
		account.ID,
		createdAt.UTC(),
	)
	s.Require().NoError(err)
}

func (s *UserRepoSuite) TestListWithFilters_SortByEmailAsc() {
	s.mustCreateUser(&service.User{Email: "z-last@example.com", Username: "z-user"})
	s.mustCreateUser(&service.User{Email: "a-first@example.com", Username: "a-user"})

	users, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
		Page:      1,
		PageSize:  10,
		SortBy:    "email",
		SortOrder: "asc",
	}, service.UserListFilters{})
	s.Require().NoError(err)
	s.Require().Len(users, 2)
	s.Require().Equal("a-first@example.com", users[0].Email)
	s.Require().Equal("z-last@example.com", users[1].Email)
}

func (s *UserRepoSuite) TestList_DefaultSortByNewestFirst() {
	first := s.mustCreateUser(&service.User{Email: "first@example.com"})
	second := s.mustCreateUser(&service.User{Email: "second@example.com"})

	users, _, err := s.repo.List(s.ctx, pagination.PaginationParams{Page: 1, PageSize: 10})
	s.Require().NoError(err)
	s.Require().Len(users, 2)
	s.Require().Equal(second.ID, users[0].ID)
	s.Require().Equal(first.ID, users[1].ID)
}

func (s *UserRepoSuite) TestCreateAndRead_PreservesSignupSourceAndActivityTimestamps() {
	lastLoginAt := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Microsecond)
	lastActiveAt := time.Now().Add(-30 * time.Minute).UTC().Truncate(time.Microsecond)

	created := s.mustCreateUser(&service.User{
		Email:        "identity-meta@example.com",
		SignupSource: "linuxdo",
		LastLoginAt:  &lastLoginAt,
		LastActiveAt: &lastActiveAt,
	})

	got, err := s.repo.GetByID(s.ctx, created.ID)
	s.Require().NoError(err)
	s.Require().Equal("linuxdo", got.SignupSource)
	s.Require().NotNil(got.LastLoginAt)
	s.Require().NotNil(got.LastActiveAt)
	s.Require().True(got.LastLoginAt.Equal(lastLoginAt))
	s.Require().True(got.LastActiveAt.Equal(lastActiveAt))
}

func (s *UserRepoSuite) TestUpdate_PersistsSignupSourceAndActivityTimestamps() {
	created := s.mustCreateUser(&service.User{Email: "identity-update@example.com"})
	lastLoginAt := time.Now().Add(-90 * time.Minute).UTC().Truncate(time.Microsecond)
	lastActiveAt := time.Now().Add(-15 * time.Minute).UTC().Truncate(time.Microsecond)

	created.SignupSource = "oidc"
	created.LastLoginAt = &lastLoginAt
	created.LastActiveAt = &lastActiveAt

	s.Require().NoError(s.repo.Update(s.ctx, created, service.UserUpdateFields{SignupSource: true, LastLoginAt: true, LastActiveAt: true}))

	got, err := s.repo.GetByID(s.ctx, created.ID)
	s.Require().NoError(err)
	s.Require().Equal("oidc", got.SignupSource)
	s.Require().NotNil(got.LastLoginAt)
	s.Require().NotNil(got.LastActiveAt)
	s.Require().True(got.LastLoginAt.Equal(lastLoginAt))
	s.Require().True(got.LastActiveAt.Equal(lastActiveAt))
}

func (s *UserRepoSuite) TestListWithFilters_SortByLastActiveAtAsc() {
	earlier := time.Now().Add(-3 * time.Hour).UTC().Truncate(time.Microsecond)
	later := time.Now().Add(-45 * time.Minute).UTC().Truncate(time.Microsecond)

	s.mustCreateUser(&service.User{Email: "nil-active@example.com"})
	s.mustCreateUser(&service.User{Email: "later-active@example.com", LastActiveAt: &later})
	s.mustCreateUser(&service.User{Email: "earlier-active@example.com", LastActiveAt: &earlier})

	users, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
		Page:      1,
		PageSize:  10,
		SortBy:    "last_active_at",
		SortOrder: "asc",
	}, service.UserListFilters{})
	s.Require().NoError(err)
	s.Require().Len(users, 3)
	s.Require().Equal("earlier-active@example.com", users[0].Email)
	s.Require().Equal("later-active@example.com", users[1].Email)
	s.Require().Equal("nil-active@example.com", users[2].Email)
}

func (s *UserRepoSuite) TestGetLatestUsedAtByUserIDs_UsesUsageLogs() {
	older := time.Now().Add(-4 * time.Hour).UTC().Truncate(time.Second)
	newer := time.Now().Add(-90 * time.Minute).UTC().Truncate(time.Second)

	userWithUsage := s.mustCreateUser(&service.User{Email: "usage-source@example.com"})
	userWithoutUsage := s.mustCreateUser(&service.User{Email: "usage-missing@example.com"})
	s.mustInsertUsageLog(userWithUsage.ID, older)
	s.mustInsertUsageLog(userWithUsage.ID, newer)

	got, err := s.repo.GetLatestUsedAtByUserIDs(s.ctx, []int64{userWithUsage.ID, userWithoutUsage.ID})
	s.Require().NoError(err)
	s.Require().Contains(got, userWithUsage.ID)
	s.Require().NotContains(got, userWithoutUsage.ID)
	s.Require().NotNil(got[userWithUsage.ID])
	s.Require().True(got[userWithUsage.ID].Equal(newer))
}

func (s *UserRepoSuite) TestListWithFilters_SortByLastUsedAtDesc_UsesUsageLogsNotLastActiveAt() {
	lastUsedOlder := time.Now().Add(-6 * time.Hour).UTC().Truncate(time.Second)
	lastUsedNewer := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	lastActiveVeryRecent := time.Now().Add(-10 * time.Minute).UTC().Truncate(time.Second)

	nilUsage := s.mustCreateUser(&service.User{Email: "nil-last-used@example.com"})
	wrongSource := s.mustCreateUser(&service.User{
		Email:        "active-not-usage@example.com",
		LastActiveAt: &lastActiveVeryRecent,
	})
	rightSource := s.mustCreateUser(&service.User{Email: "usage-wins@example.com"})

	s.mustInsertUsageLog(wrongSource.ID, lastUsedOlder)
	s.mustInsertUsageLog(rightSource.ID, lastUsedNewer)

	users, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
		Page:      1,
		PageSize:  10,
		SortBy:    "last_used_at",
		SortOrder: "desc",
	}, service.UserListFilters{})
	s.Require().NoError(err)
	s.Require().Len(users, 3)
	s.Require().Equal(rightSource.ID, users[0].ID)
	s.Require().Equal(wrongSource.ID, users[1].ID)
	s.Require().Equal(nilUsage.ID, users[2].ID)
}

func (s *UserRepoSuite) TestListWithFilters_SortByAgentInviteCount() {
	deviceInviter := s.mustCreateUser(&service.User{Email: "agent-inviter-devices@example.com"})
	rewardInviter := s.mustCreateUser(&service.User{Email: "agent-inviter-granted@example.com"})
	blockedInviter := s.mustCreateUser(&service.User{Email: "agent-inviter-blocked@example.com"})
	zeroInviter := s.mustCreateUser(&service.User{Email: "agent-inviter-zero@example.com"})
	deviceInvitee := s.mustCreateUser(&service.User{Email: "agent-invitee-devices@example.com"})
	grantedOne := s.mustCreateUser(&service.User{Email: "agent-invitee-granted-one@example.com"})
	grantedTwo := s.mustCreateUser(&service.User{Email: "agent-invitee-granted-two@example.com"})
	blockedInvitee := s.mustCreateUser(&service.User{Email: "agent-invitee-blocked@example.com"})
	revokedInvitee := s.mustCreateUser(&service.User{Email: "agent-invitee-revoked@example.com"})

	_, err := integrationDB.ExecContext(s.ctx, `
		INSERT INTO user_affiliates (user_id, aff_code, inviter_id) VALUES ($1, 'agent-sort-device', $2)
	`, deviceInvitee.ID, deviceInviter.ID)
	s.Require().NoError(err)
	_, err = integrationDB.ExecContext(s.ctx, `
		INSERT INTO agent_devices (user_id, device_id) VALUES ($1, 'one'), ($1, 'two'), ($1, 'three')
	`, deviceInvitee.ID)
	s.Require().NoError(err)
	_, err = integrationDB.ExecContext(s.ctx, `
		INSERT INTO loomex_agent_invite_rewards (inviter_id, invitee_id, play_date, hardware_hash, status)
		VALUES ($1, $2, CURRENT_DATE, 'one', 'granted'), ($1, $3, CURRENT_DATE, 'two', 'granted'),
		       ($4, $5, CURRENT_DATE, 'three', 'blocked'), ($4, $6, CURRENT_DATE, 'four', 'revoked')
	`, rewardInviter.ID, grantedOne.ID, grantedTwo.ID, blockedInviter.ID, blockedInvitee.ID, revokedInvitee.ID)
	s.Require().NoError(err)

	stats, err := s.repo.GetAgentInviteStatsByUserIDs(s.ctx, []int64{deviceInviter.ID, rewardInviter.ID, blockedInviter.ID, zeroInviter.ID})
	s.Require().NoError(err)
	s.Require().Equal(1, stats[deviceInviter.ID].TotalAgentUsers)
	s.Require().Equal(2, stats[rewardInviter.ID].TotalAgentUsers)
	s.Require().Zero(stats[blockedInviter.ID].TotalAgentUsers)
	s.Require().Zero(stats[zeroInviter.ID].TotalAgentUsers)

	for _, tc := range []struct {
		order string
		want  []int64
	}{
		{"asc", []int64{blockedInviter.ID, zeroInviter.ID, deviceInviter.ID, rewardInviter.ID}},
		{"desc", []int64{rewardInviter.ID, deviceInviter.ID, zeroInviter.ID, blockedInviter.ID}},
	} {
		s.Run(tc.order, func() {
			for page := 1; page <= 2; page++ {
				users, pag, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
					Page: page, PageSize: 2, SortBy: "agent_invite_count", SortOrder: tc.order,
				}, service.UserListFilters{Search: "agent-inviter-"})
				s.Require().NoError(err)
				s.Require().Equal(int64(4), pag.Total)
				s.Require().Len(users, 2)
				s.Require().Equal(tc.want[(page-1)*2:page*2], []int64{users[0].ID, users[1].ID})
			}
		})
	}
}

func TestUserRepoSortSuiteSmoke(_ *testing.T) {}
