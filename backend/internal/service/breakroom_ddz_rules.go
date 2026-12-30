package service

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sort"
)

// Card ID encoding (0..53):
// - 0..51: rank = id/4 + 3 (3..15 where 11=J, 12=Q, 13=K, 14=A, 15=2), suit = id%4 (0=♠,1=♥,2=♣,3=♦)
// - 52: Small Joker (rank 16)
// - 53: Big Joker   (rank 17)
type DDZHandType string

const (
	DDZHandInvalid         DDZHandType = "invalid"
	DDZHandSingle          DDZHandType = "single"
	DDZHandPair            DDZHandType = "pair"
	DDZHandTriple          DDZHandType = "triple"
	DDZHandTripleSingle    DDZHandType = "triple_single"
	DDZHandTriplePair      DDZHandType = "triple_pair"
	DDZHandStraight        DDZHandType = "straight"
	DDZHandPairStraight    DDZHandType = "pair_straight"
	DDZHandAirplane        DDZHandType = "airplane"
	DDZHandAirplaneSingle  DDZHandType = "airplane_single"
	DDZHandAirplanePair    DDZHandType = "airplane_pair"
	DDZHandFourTwoSingles  DDZHandType = "four_two_singles"
	DDZHandFourTwoPairs    DDZHandType = "four_two_pairs"
	DDZHandBomb            DDZHandType = "bomb"
	DDZHandRocket          DDZHandType = "rocket"
)

type DDZCombo struct {
	Type     DDZHandType `json:"type"`
	MainRank int         `json:"main_rank"`
	ChainLen int         `json:"chain_len"`
	Count    int         `json:"count"`
}

func DDZCardRank(card int) int {
	if card == 52 {
		return 16
	}
	if card == 53 {
		return 17
	}
	if card < 0 || card > 53 {
		return -1
	}
	return card/4 + 3
}

func DDZSortCardsDesc(cards []int) []int {
	out := append([]int(nil), cards...)
	sort.Slice(out, func(i, j int) bool {
		ri, rj := DDZCardRank(out[i]), DDZCardRank(out[j])
		if ri != rj {
			return ri > rj
		}
		return out[i] > out[j]
	})
	return out
}

func DDZValidateSubset(hand []int, played []int) bool {
	if len(played) == 0 {
		return false
	}
	have := make(map[int]int, len(hand))
	for _, c := range hand {
		have[c]++
	}
	for _, c := range played {
		if have[c] <= 0 {
			return false
		}
		have[c]--
	}
	return true
}

func DDZRemoveCards(hand []int, played []int) []int {
	rm := make(map[int]int, len(played))
	for _, c := range played {
		rm[c]++
	}
	out := make([]int, 0, len(hand)-len(played))
	for _, c := range hand {
		if rm[c] > 0 {
			rm[c]--
			continue
		}
		out = append(out, c)
	}
	return out
}

func isConsecutiveRanks(ranks []int) bool {
	if len(ranks) == 0 {
		return false
	}
	for i := 0; i < len(ranks); i++ {
		if ranks[i] >= 15 { // 2 and jokers cannot appear in straights/airplanes
			return false
		}
		if i > 0 && ranks[i] != ranks[i-1]+1 {
			return false
		}
	}
	return true
}

// DDZClassify evaluates a card play and returns its canonical combo classification.
func DDZClassify(cards []int) DDZCombo {
	n := len(cards)
	if n == 0 {
		return DDZCombo{Type: DDZHandInvalid}
	}
	counts := make(map[int]int, n)
	for _, c := range cards {
		r := DDZCardRank(c)
		if r < 3 {
			return DDZCombo{Type: DDZHandInvalid}
		}
		counts[r]++
	}

	// Rocket (Small Joker + Big Joker)
	if n == 2 && counts[16] == 1 && counts[17] == 1 {
		return DDZCombo{Type: DDZHandRocket, MainRank: 17, ChainLen: 1, Count: 2}
	}

	var byFreq [5][]int
	for r, cnt := range counts {
		if cnt > 4 {
			return DDZCombo{Type: DDZHandInvalid}
		}
		byFreq[cnt] = append(byFreq[cnt], r)
	}
	for i := 1; i <= 4; i++ {
		sort.Ints(byFreq[i])
	}

	switch n {
	case 1:
		return DDZCombo{Type: DDZHandSingle, MainRank: byFreq[1][0], ChainLen: 1, Count: 1}
	case 2:
		if len(byFreq[2]) == 1 {
			return DDZCombo{Type: DDZHandPair, MainRank: byFreq[2][0], ChainLen: 1, Count: 2}
		}
		return DDZCombo{Type: DDZHandInvalid}
	case 3:
		if len(byFreq[3]) == 1 {
			return DDZCombo{Type: DDZHandTriple, MainRank: byFreq[3][0], ChainLen: 1, Count: 3}
		}
		return DDZCombo{Type: DDZHandInvalid}
	case 4:
		if len(byFreq[4]) == 1 {
			return DDZCombo{Type: DDZHandBomb, MainRank: byFreq[4][0], ChainLen: 1, Count: 4}
		}
		if len(byFreq[3]) == 1 && len(byFreq[1]) == 1 {
			return DDZCombo{Type: DDZHandTripleSingle, MainRank: byFreq[3][0], ChainLen: 1, Count: 4}
		}
		return DDZCombo{Type: DDZHandInvalid}
	case 5:
		if len(byFreq[3]) == 1 && len(byFreq[2]) == 1 {
			return DDZCombo{Type: DDZHandTriplePair, MainRank: byFreq[3][0], ChainLen: 1, Count: 5}
		}
	case 6:
		if len(byFreq[4]) == 1 && (len(byFreq[1]) == 2 || len(byFreq[2]) == 1) {
			return DDZCombo{Type: DDZHandFourTwoSingles, MainRank: byFreq[4][0], ChainLen: 1, Count: 6}
		}
	case 8:
		if len(byFreq[4]) == 1 && len(byFreq[2]) == 2 {
			return DDZCombo{Type: DDZHandFourTwoPairs, MainRank: byFreq[4][0], ChainLen: 1, Count: 8}
		}
		if len(byFreq[4]) == 2 {
			return DDZCombo{Type: DDZHandFourTwoPairs, MainRank: byFreq[4][1], ChainLen: 1, Count: 8}
		}
	}

	// Single straight (>= 5 consecutive singles)
	if n >= 5 && len(byFreq[1]) == n && isConsecutiveRanks(byFreq[1]) {
		return DDZCombo{Type: DDZHandStraight, MainRank: byFreq[1][0], ChainLen: n, Count: n}
	}

	// Pair straight (>= 3 consecutive pairs)
	if n >= 6 && n%2 == 0 && len(byFreq[2]) == n/2 && isConsecutiveRanks(byFreq[2]) {
		return DDZCombo{Type: DDZHandPairStraight, MainRank: byFreq[2][0], ChainLen: n / 2, Count: n}
	}

	// Airplanes (pure, +singles, +pairs): allow quads to be treated as triple+single when needed
	triples := make([]int, 0, len(byFreq[3])+len(byFreq[4]))
	for r, cnt := range counts {
		if cnt >= 3 && r < 15 {
			triples = append(triples, r)
		}
	}
	sort.Ints(triples)
	if len(triples) >= 2 {
		// Find longest consecutive triple chain
		for length := len(triples); length >= 2; length-- {
			for start := len(triples) - length; start >= 0; start-- {
				chain := triples[start : start+length]
				if !isConsecutiveRanks(chain) {
					continue
				}
				if n == length*3 && len(byFreq[3]) == length && len(byFreq[4]) == 0 {
					return DDZCombo{Type: DDZHandAirplane, MainRank: chain[0], ChainLen: length, Count: n}
				}
				if n == length*4 {
					return DDZCombo{Type: DDZHandAirplaneSingle, MainRank: chain[0], ChainLen: length, Count: n}
				}
				if n == length*5 {
					// Remaining cards outside the triple chain must all be pairs
					remOK := true
					remPairs := 0
					inChain := make(map[int]bool, length)
					for _, r := range chain {
						inChain[r] = true
					}
					for r, cnt := range counts {
						used := 0
						if inChain[r] {
							used = 3
						}
						left := cnt - used
						if left == 0 {
							continue
						}
						if left%2 != 0 {
							remOK = false
							break
						}
						remPairs += left / 2
					}
					if remOK && remPairs == length {
						return DDZCombo{Type: DDZHandAirplanePair, MainRank: chain[0], ChainLen: length, Count: n}
					}
				}
			}
		}
	}

	return DDZCombo{Type: DDZHandInvalid}
}

// DDZCanBeat checks whether `next` legally beats `prev`.
func DDZCanBeat(prev, next DDZCombo) bool {
	if next.Type == DDZHandInvalid {
		return false
	}
	if prev.Type == DDZHandInvalid {
		return true
	}
	if next.Type == DDZHandRocket {
		return true
	}
	if prev.Type == DDZHandRocket {
		return false
	}
	if next.Type == DDZHandBomb {
		if prev.Type != DDZHandBomb {
			return true
		}
		return next.MainRank > prev.MainRank
	}
	if prev.Type == DDZHandBomb {
		return false
	}
	if next.Type != prev.Type || next.ChainLen != prev.ChainLen || next.Count != prev.Count {
		return false
	}
	return next.MainRank > prev.MainRank
}

func cryptoRandIntn(n int) int {
	if n <= 1 {
		return 0
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int(binary.BigEndian.Uint64(b[:]) % uint64(n))
}

// DDZDealDeck generates 3 hands of 17 cards + 3 landlord hole cards.
// When `noShuffle` is true ("不洗牌爽玩"), deals clustered blocks so bombs/straights appear more often.
func DDZDealDeck(noShuffle bool) ([3][]int, [3]int, error) {
	deck := make([]int, 54)
	for i := 0; i < 54; i++ {
		deck[i] = i
	}
	if noShuffle {
		// Group into small rank clusters of 2..4 cards, then shuffle clusters for high-action hands.
		var chunks [][]int
		for i := 0; i < 54; {
			step := 2 + cryptoRandIntn(3)
			if i+step > 54 {
				step = 54 - i
			}
			chunks = append(chunks, append([]int(nil), deck[i:i+step]...))
			i += step
		}
		for i := len(chunks) - 1; i > 0; i-- {
			j := cryptoRandIntn(i + 1)
			chunks[i], chunks[j] = chunks[j], chunks[i]
		}
		flat := make([]int, 0, 54)
		for _, ch := range chunks {
			flat = append(flat, ch...)
		}
		deck = flat
	} else {
		for i := len(deck) - 1; i > 0; i-- {
			j := cryptoRandIntn(i + 1)
			deck[i], deck[j] = deck[j], deck[i]
		}
	}

	var hands [3][]int
	for s := 0; s < 3; s++ {
		hands[s] = DDZSortCardsDesc(deck[s*17 : (s+1)*17])
	}
	var hole [3]int
	copy(hole[:], deck[51:54])
	if len(hands[0]) != 17 || len(hands[1]) != 17 || len(hands[2]) != 17 {
		return hands, hole, errors.New("failed to deal 54 cards")
	}
	return hands, hole, nil
}
