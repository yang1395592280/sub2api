package service

import "sort"

// Zero-dependency tactical Dou Dizhu AI engine for seat bot fill-in and
// Boss-Key / disconnect seamless trusteeship.

// DDZAIDecideBid estimates hand strength and returns a bid score (0..3) strictly
// higher than `currentHighestBid` or 0 (pass).
func DDZAIDecideBid(hand []int, currentHighestBid int) int {
	score := 0
	counts := map[int]int{}
	for _, c := range hand {
		counts[DDZCardRank(c)]++
	}
	if counts[17] > 0 {
		score += 4
	}
	if counts[16] > 0 {
		score += 3
	}
	score += counts[15] * 2
	score += counts[14]
	for _, cnt := range counts {
		if cnt == 4 {
			score += 5
		}
	}

	target := 0
	switch {
	case score >= 11:
		target = 3
	case score >= 7:
		target = 2
	case score >= 4:
		target = 1
	}
	if target <= currentHighestBid {
		return 0
	}
	return target
}

type ddzCandidate struct {
	cards []int
	combo DDZCombo
}

func groupCardsByRank(hand []int) map[int][]int {
	m := make(map[int][]int)
	for _, c := range hand {
		r := DDZCardRank(c)
		m[r] = append(m[r], c)
	}
	return m
}

func sortedRanks(m map[int][]int) []int {
	ranks := make([]int, 0, len(m))
	for r := range m {
		ranks = append(ranks, r)
	}
	sort.Ints(ranks)
	return ranks
}

func enumerateLegalMoves(hand []int, lastCombo DDZCombo) []ddzCandidate {
	byRank := groupCardsByRank(hand)
	ranks := sortedRanks(byRank)
	var out []ddzCandidate

	addIfBeats := func(cards []int) {
		combo := DDZClassify(cards)
		if combo.Type == DDZHandInvalid {
			return
		}
		if lastCombo.Type == DDZHandInvalid || DDZCanBeat(lastCombo, combo) {
			out = append(out, ddzCandidate{cards: append([]int(nil), cards...), combo: combo})
		}
	}

	// Singles, pairs, triples, bombs
	for _, r := range ranks {
		cs := byRank[r]
		addIfBeats(cs[:1])
		if len(cs) >= 2 {
			addIfBeats(cs[:2])
		}
		if len(cs) >= 3 {
			addIfBeats(cs[:3])
			// Triple + single kicker (prefer lowest non-bomb kicker)
			for _, kr := range ranks {
				if kr == r {
					continue
				}
				if len(byRank[kr]) == 4 {
					continue
				}
				addIfBeats(append(append([]int(nil), cs[:3]...), byRank[kr][0]))
				break
			}
			// Triple + pair kicker
			for _, kr := range ranks {
				if kr == r || len(byRank[kr]) < 2 || len(byRank[kr]) == 4 {
					continue
				}
				addIfBeats(append(append([]int(nil), cs[:3]...), byRank[kr][:2]...))
				break
			}
		}
		if len(cs) == 4 {
			addIfBeats(cs[:4])
		}
	}

	// Single straights (length 5..12)
	for i := 0; i < len(ranks); i++ {
		if ranks[i] >= 15 {
			break
		}
		chain := []int{byRank[ranks[i]][0]}
		prevR := ranks[i]
		for j := i + 1; j < len(ranks); j++ {
			if ranks[j] >= 15 || ranks[j] != prevR+1 {
				break
			}
			chain = append(chain, byRank[ranks[j]][0])
			prevR = ranks[j]
			if len(chain) >= 5 {
				addIfBeats(chain)
			}
		}
	}

	// Pair straights (length >= 3 pairs)
	var pairRanks []int
	for _, r := range ranks {
		if r < 15 && len(byRank[r]) >= 2 {
			pairRanks = append(pairRanks, r)
		}
	}
	for i := 0; i < len(pairRanks); i++ {
		chain := append([]int(nil), byRank[pairRanks[i]][:2]...)
		prevR := pairRanks[i]
		for j := i + 1; j < len(pairRanks); j++ {
			if pairRanks[j] != prevR+1 {
				break
			}
			chain = append(chain, byRank[pairRanks[j]][:2]...)
			prevR = pairRanks[j]
			if len(chain) >= 6 {
				addIfBeats(chain)
			}
		}
	}

	// Rocket
	if len(byRank[16]) == 1 && len(byRank[17]) == 1 {
		addIfBeats([]int{byRank[16][0], byRank[17][0]})
	}

	return out
}

// DDZAIChoosePlay picks a tactical play (or nil to pass).
// `allyPlayedLast` avoids wasting high cards or bombs on a farmer teammate's strong play.
func DDZAIChoosePlay(hand []int, lastCombo DDZCombo, allyPlayedLast bool, opponentMinCards int) []int {
	if len(hand) == 0 {
		return nil
	}
	// If entire remaining hand forms one valid combo that wins immediately, always play it!
	whole := DDZClassify(hand)
	if whole.Type != DDZHandInvalid && (lastCombo.Type == DDZHandInvalid || DDZCanBeat(lastCombo, whole)) {
		return DDZSortCardsDesc(hand)
	}

	candidates := enumerateLegalMoves(hand, lastCombo)
	if len(candidates) == 0 {
		return nil
	}

	// Free lead turn: prefer shedding longer chains / triples / pairs from low ranks first.
	if lastCombo.Type == DDZHandInvalid {
		sort.Slice(candidates, func(i, j int) bool {
			ci, cj := candidates[i].combo, candidates[j].combo
			// Avoid burning bombs/rockets on a free lead unless opponent is about to win
			bi := ci.Type == DDZHandBomb || ci.Type == DDZHandRocket
			bj := cj.Type == DDZHandBomb || cj.Type == DDZHandRocket
			if bi != bj {
				return !bi
			}
			if ci.Count != cj.Count {
				return ci.Count > cj.Count
			}
			return ci.MainRank < cj.MainRank
		})
		return DDZSortCardsDesc(candidates[0].cards)
	}

	// Follow turn: if teammate already played a strong card (>= A) and opponent isn't critical, pass.
	if allyPlayedLast && lastCombo.MainRank >= 14 && opponentMinCards > 2 {
		return nil
	}

	// Prefer smallest non-bomb response; only use bomb/rocket if opponent is low on cards or urgent.
	sort.Slice(candidates, func(i, j int) bool {
		ci, cj := candidates[i].combo, candidates[j].combo
		bi := ci.Type == DDZHandBomb || ci.Type == DDZHandRocket
		bj := cj.Type == DDZHandBomb || cj.Type == DDZHandRocket
		if bi != bj {
			return !bi
		}
		return ci.MainRank < cj.MainRank
	})

	best := candidates[0]
	if (best.combo.Type == DDZHandBomb || best.combo.Type == DDZHandRocket) && allyPlayedLast {
		return nil
	}
	if (best.combo.Type == DDZHandBomb || best.combo.Type == DDZHandRocket) && opponentMinCards > 5 && len(hand) > 6 {
		return nil
	}
	return DDZSortCardsDesc(best.cards)
}
