package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func cardID(rank, suit int) int {
	if rank == 16 {
		return 52
	}
	if rank == 17 {
		return 53
	}
	return (rank-3)*4 + suit
}

func TestBreakroomDDZRulesClassificationAndBeating(t *testing.T) {
	// Straight 7-8-9-10-J
	straight := DDZClassify([]int{cardID(7, 0), cardID(8, 1), cardID(9, 2), cardID(10, 3), cardID(11, 0)})
	require.Equal(t, DDZHandStraight, straight.Type)
	require.Equal(t, 7, straight.MainRank)
	require.Equal(t, 5, straight.ChainLen)

	higherStraight := DDZClassify([]int{cardID(8, 0), cardID(9, 1), cardID(10, 2), cardID(11, 3), cardID(12, 0)})
	require.True(t, DDZCanBeat(straight, higherStraight))
	require.False(t, DDZCanBeat(higherStraight, straight))

	// Bomb beats straight, rocket beats bomb
	bomb := DDZClassify([]int{cardID(5, 0), cardID(5, 1), cardID(5, 2), cardID(5, 3)})
	require.Equal(t, DDZHandBomb, bomb.Type)
	require.True(t, DDZCanBeat(higherStraight, bomb))

	rocket := DDZClassify([]int{52, 53})
	require.Equal(t, DDZHandRocket, rocket.Type)
	require.True(t, DDZCanBeat(bomb, rocket))
	require.False(t, DDZCanBeat(rocket, bomb))

	// Airplane + singles: 333444 + 7 + 9
	plane := DDZClassify([]int{
		cardID(3, 0), cardID(3, 1), cardID(3, 2),
		cardID(4, 0), cardID(4, 1), cardID(4, 2),
		cardID(7, 0), cardID(9, 1),
	})
	require.Equal(t, DDZHandAirplaneSingle, plane.Type)
	require.Equal(t, 2, plane.ChainLen)
}

func TestBreakroomDDZDealAndFullBotMatch(t *testing.T) {
	for _, noShuffle := range []bool{false, true} {
		hands, hole, err := DDZDealDeck(noShuffle)
		require.NoError(t, err)
		seen := make(map[int]bool, 54)
		for s := 0; s < 3; s++ {
			require.Len(t, hands[s], 17)
			for _, c := range hands[s] {
				require.False(t, seen[c])
				seen[c] = true
			}
		}
		for _, c := range hole {
			require.False(t, seen[c])
			seen[c] = true
		}
		require.Len(t, seen, 54)
	}

	// Simulate human occupying table + adding 2 bots + Boss-Key trusteeship running match to settlement
	hub := NewBreakroomDDZHub()
	_, cleanup := hub.RegisterConn(1001, "测试牌友")
	defer cleanup()

	hub.mu.Lock()
	hub.handleSitLocked(1001, "table-01", 0, "")
	hub.handleAddBotLocked(1001)
	r := hub.rooms["table-01"]
	require.Equal(t, DDZPhaseBidding, r.phase)
	// Enable Boss-Key trusteeship for seat 0 so automated turns complete the entire match
	r.seats[0].Trusteeship = true
	hub.mu.Unlock()

	for step := 0; step < 300; step++ {
		hub.stepAutomatedTurns()
		hub.mu.Lock()
		done := r.phase == DDZPhaseSettled
		hub.mu.Unlock()
		if done {
			break
		}
	}

	hub.mu.Lock()
	require.Equal(t, DDZPhaseSettled, r.phase)
	require.NotEmpty(t, r.winnerRole)
	hub.mu.Unlock()
}
