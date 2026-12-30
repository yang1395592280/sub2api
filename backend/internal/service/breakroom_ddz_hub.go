package service

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

const (
	DDZDefaultFreeBeans = 10000
	DDZMinFreeBeans     = 1000
	DDZDefaultBaseScore = 100
	DDZTurnTimeoutSec   = 20
)

type DDZPhase string

const (
	DDZPhaseWaiting DDZPhase = "waiting"
	DDZPhaseBidding DDZPhase = "bidding"
	DDZPhasePlaying DDZPhase = "playing"
	DDZPhaseSettled DDZPhase = "settled"
)

type DDZPlayerProfile struct {
	UserID   int64  `json:"user_id"`
	Nickname string `json:"nickname"`
	Beans    int64  `json:"beans"`
	Wins     int    `json:"wins"`
	Games    int    `json:"games"`
	Streak   int    `json:"streak"`
	BestStrk int    `json:"best_streak"`
}

type DDZSeatState struct {
	SeatIndex     int    `json:"seat_index"`
	Occupied      bool   `json:"occupied"`
	IsBot         bool   `json:"is_bot"`
	UserID        int64  `json:"user_id"`
	Nickname      string `json:"nickname"`
	Beans         int64  `json:"beans"`
	Ready         bool   `json:"ready"`
	Trusteeship   bool   `json:"trusteeship"`
	Disconnected  bool   `json:"disconnected"`
	CardCount     int    `json:"card_count"`
	LastAction    string `json:"last_action"` // "" | "bid_0".."bid_3" | "play" | "pass"
	LastPlayed    []int  `json:"last_played,omitempty"`
	LastComboType string `json:"last_combo_type,omitempty"`
	hand          []int  // Server-authoritative private hand (NEVER serialized directly to other players)
}

type DDZLobbyRoomSummary struct {
	RoomID       string         `json:"room_id"`
	Title        string         `json:"title"`
	Mode         string         `json:"mode"` // "classic" | "no_shuffle"
	Private      bool           `json:"private"`
	Phase        DDZPhase       `json:"phase"`
	SeatedCount  int            `json:"seated_count"`
	BaseScore    int64          `json:"base_score"`
	Multiplier   int            `json:"multiplier"`
	FeeMode      string         `json:"fee_mode"` // Always "free" in M4; reserved for future welfare_ticket
	EntryFee     float64        `json:"entry_welfare_fee"`
	Seats        []DDZSeatState `json:"seats"`
	WaitSinceMs  int64          `json:"wait_since_ms"`
}

type DDZRoomViewForSeat struct {
	RoomID        string         `json:"room_id"`
	Title         string         `json:"title"`
	Mode          string         `json:"mode"`
	Private       bool           `json:"private"`
	Passcode      string         `json:"passcode,omitempty"`
	Phase         DDZPhase       `json:"phase"`
	MySeat        int            `json:"my_seat"`
	MyHand        []int          `json:"my_hand"`
	HoleCards     []int          `json:"hole_cards,omitempty"` // Revealed once landlord is decided
	LandlordSeat  int            `json:"landlord_seat"`
	CurrentTurn   int            `json:"current_turn"`
	HighestBid    int            `json:"highest_bid"`
	BaseScore     int64          `json:"base_score"`
	Multiplier    int            `json:"multiplier"`
	LastPlaySeat  int            `json:"last_play_seat"`
	LastPlayCards []int          `json:"last_play_cards,omitempty"`
	LastCombo     DDZCombo       `json:"last_combo"`
	TurnDeadline  int64          `json:"turn_deadline_ms"`
	WinnerRole    string         `json:"winner_role,omitempty"` // "landlord" | "farmers"
	DeltaBeans    [3]int64       `json:"delta_beans,omitempty"`
	Seats         []DDZSeatState `json:"seats"`
}

type DDZClientEnvelope struct {
	Type     string `json:"type"`
	RoomID   string `json:"room_id,omitempty"`
	Seat     int    `json:"seat,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Passcode string `json:"passcode,omitempty"`
	Bid      int    `json:"bid,omitempty"`
	Cards    []int  `json:"cards,omitempty"`
	Enabled  bool   `json:"enabled,omitempty"`
}

type DDZServerEnvelope struct {
	Type       string                `json:"type"`
	Error      string                `json:"error,omitempty"`
	Profile    *DDZPlayerProfile     `json:"profile,omitempty"`
	Online     int                   `json:"online,omitempty"`
	Rooms      []DDZLobbyRoomSummary `json:"rooms,omitempty"`
	Room       *DDZRoomViewForSeat   `json:"room,omitempty"`
	ActiveRoom string                `json:"active_room_id,omitempty"`
	Notice     string                `json:"notice,omitempty"`
}

type ddzConnSession struct {
	userID   int64
	nickname string
	sendCh   chan []byte
}

type ddzRoom struct {
	id            string
	title         string
	mode          string // "classic" | "no_shuffle"
	private       bool
	passcode      string
	feeMode       string
	entryFee      float64
	baseScore     int64
	phase         DDZPhase
	seats         [3]DDZSeatState
	holeCards     [3]int
	landlordSeat  int
	currentTurn   int
	bidTurnCount  int
	highestBid    int
	highestBidder int
	multiplier    int
	lastPlaySeat  int
	lastPlayCards []int
	lastCombo     DDZCombo
	passStreak    int
	turnDeadline  int64
	waitSinceMs   int64
	winnerRole    string
	deltaBeans    [3]int64
	playCounts    [3]int
}

type BreakroomDDZHub struct {
	mu       sync.Mutex
	conns    map[int64]*ddzConnSession
	profiles map[int64]*DDZPlayerProfile
	rooms    map[string]*ddzRoom
	roomList []string
	userRoom map[int64]string
	nextSeq  int
}

var (
	defaultDDZHubOnce sync.Once
	defaultDDZHub     *BreakroomDDZHub
)

func DefaultBreakroomDDZHub() *BreakroomDDZHub {
	defaultDDZHubOnce.Do(func() {
		defaultDDZHub = NewBreakroomDDZHub()
	})
	return defaultDDZHub
}

func NewBreakroomDDZHub() *BreakroomDDZHub {
	h := &BreakroomDDZHub{
		conns:    make(map[int64]*ddzConnSession),
		profiles: make(map[int64]*DDZPlayerProfile),
		rooms:    make(map[string]*ddzRoom),
		userRoom: make(map[int64]string),
	}
	// Pre-create 6 permanent public tables matching the精工原生 lobby layout
	presets := []struct {
		id, title, mode string
	}{
		{"table-01", "#01 经典三人桌", "classic"},
		{"table-02", "#02 经典三人桌", "classic"},
		{"table-03", "#03 不洗牌爆炸桌", "no_shuffle"},
		{"table-04", "#04 经典三人桌", "classic"},
		{"table-05", "#05 不洗牌爽玩桌", "no_shuffle"},
		{"table-06", "#06 空闲自由桌", "classic"},
	}
	for _, p := range presets {
		r := newEmptyDDZRoom(p.id, p.title, p.mode, false, "")
		h.rooms[p.id] = r
		h.roomList = append(h.roomList, p.id)
	}
	go h.tickerLoop()
	return h
}

func newEmptyDDZRoom(id, title, mode string, private bool, passcode string) *ddzRoom {
	if mode != "no_shuffle" {
		mode = "classic"
	}
	r := &ddzRoom{
		id:            id,
		title:         title,
		mode:          mode,
		private:       private,
		passcode:      passcode,
		feeMode:       "free",
		entryFee:      0,
		baseScore:     DDZDefaultBaseScore,
		phase:         DDZPhaseWaiting,
		landlordSeat:  -1,
		currentTurn:   -1,
		highestBidder: -1,
		lastPlaySeat:  -1,
		multiplier:    1,
	}
	for i := 0; i < 3; i++ {
		r.seats[i].SeatIndex = i
	}
	return r
}

func (h *BreakroomDDZHub) ensureProfileLocked(userID int64, nickname string) *DDZPlayerProfile {
	p, ok := h.profiles[userID]
	if !ok {
		if nickname == "" {
			nickname = fmt.Sprintf("牌友%d", userID%10000)
		}
		p = &DDZPlayerProfile{
			UserID:   userID,
			Nickname: nickname,
			Beans:    DDZDefaultFreeBeans,
		}
		h.profiles[userID] = p
	} else if nickname != "" {
		p.Nickname = nickname
	}
	// Free mode auto-refill when below 1,000 beans
	if p.Beans < DDZMinFreeBeans {
		p.Beans = DDZDefaultFreeBeans
	}
	return p
}

func (h *BreakroomDDZHub) GetProfile(userID int64, nickname string) DDZPlayerProfile {
	h.mu.Lock()
	defer h.mu.Unlock()
	return *h.ensureProfileLocked(userID, nickname)
}

func (h *BreakroomDDZHub) RegisterConn(userID int64, nickname string) (<-chan []byte, func()) {
	h.mu.Lock()
	prof := h.ensureProfileLocked(userID, nickname)
	if old, exists := h.conns[userID]; exists {
		close(old.sendCh)
	}
	sess := &ddzConnSession{
		userID:   userID,
		nickname: prof.Nickname,
		sendCh:   make(chan []byte, 64),
	}
	h.conns[userID] = sess

	// Reconnect if user already sits in an active room
	activeRoomID := h.userRoom[userID]
	if activeRoomID != "" {
		if r := h.rooms[activeRoomID]; r != nil {
			for i := 0; i < 3; i++ {
				if r.seats[i].Occupied && !r.seats[i].IsBot && r.seats[i].UserID == userID {
					r.seats[i].Disconnected = false
					r.seats[i].Trusteeship = false
				}
			}
			h.sendRoomStateToSeatLocked(r, h.findUserSeatLocked(r, userID))
		}
	}
	h.sendLobbySnapshotLocked(sess, activeRoomID)
	h.broadcastLobbyLocked()
	h.mu.Unlock()

	cleanup := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if cur, ok := h.conns[userID]; ok && cur == sess {
			delete(h.conns, userID)
		}
		if rid := h.userRoom[userID]; rid != "" {
			if r := h.rooms[rid]; r != nil {
				seatIdx := h.findUserSeatLocked(r, userID)
				if seatIdx >= 0 {
					if r.phase == DDZPhaseWaiting || r.phase == DDZPhaseSettled {
						h.vacateSeatLocked(r, seatIdx)
					} else {
						// Mid-match disconnect or Boss-Key close: enable seamless AI trusteeship!
						r.seats[seatIdx].Disconnected = true
						r.seats[seatIdx].Trusteeship = true
						h.broadcastRoomStateLocked(r)
					}
				}
			}
		}
		h.broadcastLobbyLocked()
	}
	return sess.sendCh, cleanup
}

func (h *BreakroomDDZHub) HandleClientMessage(userID int64, raw []byte) {
	var msg DDZClientEnvelope
	if err := json.Unmarshal(raw, &msg); err != nil {
		h.sendError(userID, "无效的牌桌指令格式")
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	switch msg.Type {
	case "lobby.subscribe":
		if sess := h.conns[userID]; sess != nil {
			h.sendLobbySnapshotLocked(sess, h.userRoom[userID])
		}
	case "lobby.quick_match":
		h.handleQuickMatchLocked(userID, msg.Mode)
	case "room.sit":
		h.handleSitLocked(userID, msg.RoomID, msg.Seat, msg.Passcode)
	case "room.create_private":
		h.handleCreatePrivateLocked(userID, msg.Mode)
	case "room.leave":
		h.handleLeaveLocked(userID)
	case "room.add_bot":
		h.handleAddBotLocked(userID)
	case "room.ready":
		h.handleReadyLocked(userID)
	case "game.bid":
		h.handleBidLocked(userID, msg.Bid)
	case "game.play":
		h.handlePlayLocked(userID, msg.Cards)
	case "game.pass":
		h.handlePassLocked(userID)
	case "game.trusteeship":
		h.handleTrusteeshipLocked(userID, msg.Enabled)
	default:
		h.sendErrorLocked(userID, "不支持的操作指令: "+msg.Type)
	}
}

func (h *BreakroomDDZHub) sendToUserLocked(userID int64, env DDZServerEnvelope) {
	sess := h.conns[userID]
	if sess == nil {
		return
	}
	data, err := json.Marshal(env)
	if err != nil {
		return
	}
	select {
	case sess.sendCh <- data:
	default:
	}
}

func (h *BreakroomDDZHub) sendError(userID int64, errMsg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sendErrorLocked(userID, errMsg)
}

func (h *BreakroomDDZHub) sendErrorLocked(userID int64, errMsg string) {
	h.sendToUserLocked(userID, DDZServerEnvelope{Type: "error", Error: errMsg})
}

func (h *BreakroomDDZHub) buildLobbySummariesLocked() []DDZLobbyRoomSummary {
	out := make([]DDZLobbyRoomSummary, 0, len(h.roomList))
	for _, rid := range h.roomList {
		r := h.rooms[rid]
		if r == nil {
			continue
		}
		seated := 0
		seatsCopy := make([]DDZSeatState, 3)
		for i := 0; i < 3; i++ {
			seatsCopy[i] = r.seats[i]
			seatsCopy[i].hand = nil
			if r.seats[i].Occupied {
				seated++
			}
		}
		out = append(out, DDZLobbyRoomSummary{
			RoomID:      r.id,
			Title:       r.title,
			Mode:        r.mode,
			Private:     r.private,
			Phase:       r.phase,
			SeatedCount: seated,
			BaseScore:   r.baseScore,
			Multiplier:  r.multiplier,
			FeeMode:     r.feeMode,
			EntryFee:    r.entryFee,
			Seats:       seatsCopy,
			WaitSinceMs: r.waitSinceMs,
		})
	}
	return out
}

func (h *BreakroomDDZHub) sendLobbySnapshotLocked(sess *ddzConnSession, activeRoomID string) {
	prof := h.ensureProfileLocked(sess.userID, sess.nickname)
	pCopy := *prof
	env := DDZServerEnvelope{
		Type:       "lobby.snapshot",
		Profile:    &pCopy,
		Online:     len(h.conns),
		Rooms:      h.buildLobbySummariesLocked(),
		ActiveRoom: activeRoomID,
	}
	h.sendToUserLocked(sess.userID, env)
}

func (h *BreakroomDDZHub) broadcastLobbyLocked() {
	rooms := h.buildLobbySummariesLocked()
	online := len(h.conns)
	for uid, sess := range h.conns {
		prof := h.ensureProfileLocked(uid, sess.nickname)
		pCopy := *prof
		h.sendToUserLocked(uid, DDZServerEnvelope{
			Type:       "lobby.snapshot",
			Profile:    &pCopy,
			Online:     online,
			Rooms:      rooms,
			ActiveRoom: h.userRoom[uid],
		})
	}
}

func (h *BreakroomDDZHub) findUserSeatLocked(r *ddzRoom, userID int64) int {
	for i := 0; i < 3; i++ {
		if r.seats[i].Occupied && !r.seats[i].IsBot && r.seats[i].UserID == userID {
			return i
		}
	}
	return -1
}

func (h *BreakroomDDZHub) sendRoomStateToSeatLocked(r *ddzRoom, seatIdx int) {
	if seatIdx < 0 || seatIdx > 2 {
		return
	}
	seat := r.seats[seatIdx]
	if !seat.Occupied || seat.IsBot {
		return
	}
	seatsPub := make([]DDZSeatState, 3)
	for i := 0; i < 3; i++ {
		seatsPub[i] = r.seats[i]
		seatsPub[i].hand = nil // Never leak other players' private cards
		seatsPub[i].CardCount = len(r.seats[i].hand)
	}
	var hole []int
	if r.phase == DDZPhasePlaying || r.phase == DDZPhaseSettled {
		hole = append([]int(nil), r.holeCards[:]...)
	}
	view := &DDZRoomViewForSeat{
		RoomID:        r.id,
		Title:         r.title,
		Mode:          r.mode,
		Private:       r.private,
		Passcode:      r.passcode,
		Phase:         r.phase,
		MySeat:        seatIdx,
		MyHand:        append([]int(nil), seat.hand...),
		HoleCards:     hole,
		LandlordSeat:  r.landlordSeat,
		CurrentTurn:   r.currentTurn,
		HighestBid:    r.highestBid,
		BaseScore:     r.baseScore,
		Multiplier:    r.multiplier,
		LastPlaySeat:  r.lastPlaySeat,
		LastPlayCards: append([]int(nil), r.lastPlayCards...),
		LastCombo:     r.lastCombo,
		TurnDeadline:  r.turnDeadline,
		WinnerRole:    r.winnerRole,
		DeltaBeans:    r.deltaBeans,
		Seats:         seatsPub,
	}
	h.sendToUserLocked(seat.UserID, DDZServerEnvelope{
		Type: "room.state",
		Room: view,
	})
}

func (h *BreakroomDDZHub) broadcastRoomStateLocked(r *ddzRoom) {
	for i := 0; i < 3; i++ {
		if r.seats[i].Occupied && !r.seats[i].IsBot {
			h.sendRoomStateToSeatLocked(r, i)
		}
	}
}

func (h *BreakroomDDZHub) handleQuickMatchLocked(userID int64, preferredMode string) {
	if existing := h.userRoom[userID]; existing != "" {
		if r := h.rooms[existing]; r != nil {
			h.sendRoomStateToSeatLocked(r, h.findUserSeatLocked(r, userID))
			return
		}
	}
	// Prefer public waiting table with 2 players (instant start), then 1 player, then empty.
	var bestRoom *ddzRoom
	bestScore := -1
	for _, rid := range h.roomList {
		r := h.rooms[rid]
		if r == nil || r.private || r.phase != DDZPhaseWaiting {
			continue
		}
		if preferredMode != "" && preferredMode != "all" && r.mode != preferredMode {
			continue
		}
		cnt := 0
		for i := 0; i < 3; i++ {
			if r.seats[i].Occupied {
				cnt++
			}
		}
		if cnt >= 3 {
			continue
		}
		if cnt > bestScore {
			bestScore = cnt
			bestRoom = r
		}
	}
	if bestRoom == nil {
		h.sendErrorLocked(userID, "当前暂无空闲公开牌桌，请创建一个私密桌")
		return
	}
	h.handleSitLocked(userID, bestRoom.id, -1, "")
}

func (h *BreakroomDDZHub) handleCreatePrivateLocked(userID int64, mode string) {
	h.handleLeaveLocked(userID)
	h.nextSeq++
	rid := fmt.Sprintf("priv-%03d", h.nextSeq)
	passcode := fmt.Sprintf("%04d", 1000+cryptoRandIntn(9000))
	title := fmt.Sprintf("私密好友桌 #%s", passcode)
	r := newEmptyDDZRoom(rid, title, mode, true, passcode)
	h.rooms[rid] = r
	h.roomList = append(h.roomList, rid)
	h.handleSitLocked(userID, rid, 0, passcode)
}

func (h *BreakroomDDZHub) handleSitLocked(userID int64, roomID string, seatIdx int, passcode string) {
	// Also allow joining a private room directly by 4-digit passcode
	r := h.rooms[roomID]
	if r == nil && passcode != "" {
		for _, cand := range h.rooms {
			if cand.private && cand.passcode == passcode {
				r = cand
				break
			}
		}
	}
	if r == nil {
		h.sendErrorLocked(userID, "牌桌不存在或口令错误")
		return
	}
	if r.private && r.passcode != passcode && h.userRoom[userID] != r.id {
		h.sendErrorLocked(userID, "私密房口令不正确")
		return
	}
	if cur := h.userRoom[userID]; cur != "" && cur != r.id {
		h.handleLeaveLocked(userID)
	}
	if existingSeat := h.findUserSeatLocked(r, userID); existingSeat >= 0 {
		h.sendRoomStateToSeatLocked(r, existingSeat)
		return
	}
	if r.phase != DDZPhaseWaiting {
		h.sendErrorLocked(userID, "该牌桌已开局，请选择其他空位")
		return
	}

	targetSeat := -1
	if seatIdx >= 0 && seatIdx < 3 && !r.seats[seatIdx].Occupied {
		targetSeat = seatIdx
	} else {
		for i := 0; i < 3; i++ {
			if !r.seats[i].Occupied {
				targetSeat = i
				break
			}
		}
	}
	if targetSeat < 0 {
		h.sendErrorLocked(userID, "该牌桌已满员")
		return
	}

	nick := ""
	if sess := h.conns[userID]; sess != nil {
		nick = sess.nickname
	}
	prof := h.ensureProfileLocked(userID, nick)
	r.seats[targetSeat] = DDZSeatState{
		SeatIndex: targetSeat,
		Occupied:  true,
		IsBot:     false,
		UserID:    userID,
		Nickname:  prof.Nickname,
		Beans:     prof.Beans,
		Ready:     true,
	}
	if r.waitSinceMs == 0 {
		r.waitSinceMs = time.Now().UnixMilli()
	}
	h.userRoom[userID] = r.id
	h.tryStartMatchLocked(r)
	h.broadcastRoomStateLocked(r)
	h.broadcastLobbyLocked()
}

func (h *BreakroomDDZHub) vacateSeatLocked(r *ddzRoom, seatIdx int) {
	s := r.seats[seatIdx]
	if s.Occupied && !s.IsBot {
		delete(h.userRoom, s.UserID)
	}
	r.seats[seatIdx] = DDZSeatState{SeatIndex: seatIdx}
	// If no human players remain in the room, clear bots & recycle private rooms
	humans := 0
	for i := 0; i < 3; i++ {
		if r.seats[i].Occupied && !r.seats[i].IsBot {
			humans++
		}
	}
	if humans == 0 {
		for i := 0; i < 3; i++ {
			r.seats[i] = DDZSeatState{SeatIndex: i}
		}
		r.phase = DDZPhaseWaiting
		r.waitSinceMs = 0
		r.landlordSeat = -1
		r.currentTurn = -1
		r.multiplier = 1
		if r.private {
			delete(h.rooms, r.id)
			nextList := make([]string, 0, len(h.roomList))
			for _, id := range h.roomList {
				if id != r.id {
					nextList = append(nextList, id)
				}
			}
			h.roomList = nextList
		}
	}
}

func (h *BreakroomDDZHub) handleLeaveLocked(userID int64) {
	rid := h.userRoom[userID]
	if rid == "" {
		return
	}
	r := h.rooms[rid]
	if r == nil {
		delete(h.userRoom, userID)
		return
	}
	seatIdx := h.findUserSeatLocked(r, userID)
	if seatIdx < 0 {
		delete(h.userRoom, userID)
		return
	}
	if r.phase == DDZPhaseBidding || r.phase == DDZPhasePlaying {
		// Allow graceful exit with AI taking over the seat until match ends
		r.seats[seatIdx].Trusteeship = true
		r.seats[seatIdx].Disconnected = true
		delete(h.userRoom, userID)
		h.broadcastRoomStateLocked(r)
		h.broadcastLobbyLocked()
		return
	}
	h.vacateSeatLocked(r, seatIdx)
	h.broadcastRoomStateLocked(r)
	h.broadcastLobbyLocked()
}

func (h *BreakroomDDZHub) handleAddBotLocked(userID int64) {
	rid := h.userRoom[userID]
	r := h.rooms[rid]
	if r == nil || r.phase != DDZPhaseWaiting {
		return
	}
	botNames := []string{"精工AI·青霜", "精工AI·墨羽", "精工AI·云川"}
	added := false
	for i := 0; i < 3; i++ {
		if !r.seats[i].Occupied {
			r.seats[i] = DDZSeatState{
				SeatIndex: i,
				Occupied:  true,
				IsBot:     true,
				UserID:    int64(-100 - i),
				Nickname:  botNames[i],
				Beans:     DDZDefaultFreeBeans,
				Ready:     true,
			}
			added = true
		}
	}
	if added {
		h.tryStartMatchLocked(r)
		h.broadcastRoomStateLocked(r)
		h.broadcastLobbyLocked()
	}
}

func (h *BreakroomDDZHub) handleReadyLocked(userID int64) {
	rid := h.userRoom[userID]
	r := h.rooms[rid]
	if r == nil {
		return
	}
	seatIdx := h.findUserSeatLocked(r, userID)
	if seatIdx < 0 {
		return
	}
	if r.phase == DDZPhaseSettled {
		r.phase = DDZPhaseWaiting
		for i := 0; i < 3; i++ {
			if r.seats[i].Occupied {
				r.seats[i].Ready = r.seats[i].IsBot
				r.seats[i].LastAction = ""
				r.seats[i].LastPlayed = nil
				r.seats[i].LastComboType = ""
				r.seats[i].hand = nil
			}
		}
	}
	r.seats[seatIdx].Ready = true
	h.tryStartMatchLocked(r)
	h.broadcastRoomStateLocked(r)
	h.broadcastLobbyLocked()
}

func (h *BreakroomDDZHub) tryStartMatchLocked(r *ddzRoom) {
	if r.phase != DDZPhaseWaiting {
		return
	}
	for i := 0; i < 3; i++ {
		if !r.seats[i].Occupied || !r.seats[i].Ready {
			return
		}
	}
	hands, hole, err := DDZDealDeck(r.mode == "no_shuffle")
	if err != nil {
		return
	}
	r.phase = DDZPhaseBidding
	r.holeCards = hole
	r.landlordSeat = -1
	r.highestBid = 0
	r.highestBidder = -1
	r.bidTurnCount = 0
	r.multiplier = 1
	r.lastPlaySeat = -1
	r.lastPlayCards = nil
	r.lastCombo = DDZCombo{Type: DDZHandInvalid}
	r.passStreak = 0
	r.winnerRole = ""
	r.deltaBeans = [3]int64{}
	r.playCounts = [3]int{}
	r.currentTurn = cryptoRandIntn(3)
	r.turnDeadline = time.Now().Add(DDZTurnTimeoutSec * time.Second).UnixMilli()
	for i := 0; i < 3; i++ {
		r.seats[i].hand = hands[i]
		r.seats[i].CardCount = len(hands[i])
		r.seats[i].LastAction = ""
		r.seats[i].LastPlayed = nil
		r.seats[i].LastComboType = ""
	}
}

func (h *BreakroomDDZHub) handleBidLocked(userID int64, bid int) {
	rid := h.userRoom[userID]
	r := h.rooms[rid]
	if r == nil || r.phase != DDZPhaseBidding {
		return
	}
	seatIdx := h.findUserSeatLocked(r, userID)
	if seatIdx != r.currentTurn {
		return
	}
	h.applyBidLocked(r, seatIdx, bid)
	h.broadcastRoomStateLocked(r)
}

func (h *BreakroomDDZHub) applyBidLocked(r *ddzRoom, seatIdx int, bid int) {
	if bid < 0 || bid > 3 || (bid > 0 && bid <= r.highestBid) {
		bid = 0
	}
	r.seats[seatIdx].LastAction = fmt.Sprintf("bid_%d", bid)
	r.bidTurnCount++
	if bid > r.highestBid {
		r.highestBid = bid
		r.highestBidder = seatIdx
	}

	if r.highestBid == 3 || r.bidTurnCount >= 3 {
		landlord := r.highestBidder
		if landlord < 0 {
			landlord = seatIdx
			r.highestBid = 1
		}
		r.landlordSeat = landlord
		r.multiplier = r.highestBid
		r.seats[landlord].hand = DDZSortCardsDesc(append(r.seats[landlord].hand, r.holeCards[:]...))
		r.seats[landlord].CardCount = len(r.seats[landlord].hand)
		r.phase = DDZPhasePlaying
		r.currentTurn = landlord
		r.lastPlaySeat = -1
		r.lastCombo = DDZCombo{Type: DDZHandInvalid}
		r.lastPlayCards = nil
		r.passStreak = 0
		r.turnDeadline = time.Now().Add(DDZTurnTimeoutSec * time.Second).UnixMilli()
		for i := 0; i < 3; i++ {
			r.seats[i].LastAction = ""
		}
		return
	}
	r.currentTurn = (seatIdx + 1) % 3
	r.turnDeadline = time.Now().Add(DDZTurnTimeoutSec * time.Second).UnixMilli()
}

func (h *BreakroomDDZHub) handlePlayLocked(userID int64, cards []int) {
	rid := h.userRoom[userID]
	r := h.rooms[rid]
	if r == nil || r.phase != DDZPhasePlaying {
		return
	}
	seatIdx := h.findUserSeatLocked(r, userID)
	if seatIdx != r.currentTurn {
		h.sendErrorLocked(userID, "尚未轮到您出牌")
		return
	}
	if err := h.applyPlayLocked(r, seatIdx, cards); err != nil {
		h.sendErrorLocked(userID, err.Error())
		return
	}
	h.broadcastRoomStateLocked(r)
	if r.phase == DDZPhaseSettled {
		h.broadcastLobbyLocked()
	}
}

func (h *BreakroomDDZHub) applyPlayLocked(r *ddzRoom, seatIdx int, cards []int) error {
	if !DDZValidateSubset(r.seats[seatIdx].hand, cards) {
		return fmt.Errorf("出牌非法：手牌中不包含所选牌张")
	}
	combo := DDZClassify(cards)
	if combo.Type == DDZHandInvalid {
		return fmt.Errorf("不符合斗地主合法牌型")
	}
	prev := r.lastCombo
	if r.lastPlaySeat == -1 || r.lastPlaySeat == seatIdx {
		prev = DDZCombo{Type: DDZHandInvalid}
	}
	if !DDZCanBeat(prev, combo) {
		return fmt.Errorf("所选牌型无法压过上家")
	}

	sorted := DDZSortCardsDesc(cards)
	r.seats[seatIdx].hand = DDZRemoveCards(r.seats[seatIdx].hand, sorted)
	r.seats[seatIdx].CardCount = len(r.seats[seatIdx].hand)
	r.seats[seatIdx].LastAction = "play"
	r.seats[seatIdx].LastPlayed = sorted
	r.seats[seatIdx].LastComboType = string(combo.Type)
	r.playCounts[seatIdx]++
	r.lastPlaySeat = seatIdx
	r.lastPlayCards = sorted
	r.lastCombo = combo
	r.passStreak = 0

	if combo.Type == DDZHandBomb || combo.Type == DDZHandRocket {
		r.multiplier *= 2
	}

	if len(r.seats[seatIdx].hand) == 0 {
		h.settleMatchLocked(r, seatIdx)
		return nil
	}

	r.currentTurn = (seatIdx + 1) % 3
	r.turnDeadline = time.Now().Add(DDZTurnTimeoutSec * time.Second).UnixMilli()
	return nil
}

func (h *BreakroomDDZHub) handlePassLocked(userID int64) {
	rid := h.userRoom[userID]
	r := h.rooms[rid]
	if r == nil || r.phase != DDZPhasePlaying {
		return
	}
	seatIdx := h.findUserSeatLocked(r, userID)
	if seatIdx != r.currentTurn {
		return
	}
	if r.lastPlaySeat == -1 || r.lastPlaySeat == seatIdx {
		h.sendErrorLocked(userID, "本轮由您首出，不能选择不出")
		return
	}
	h.applyPassLocked(r, seatIdx)
	h.broadcastRoomStateLocked(r)
}

func (h *BreakroomDDZHub) applyPassLocked(r *ddzRoom, seatIdx int) {
	r.seats[seatIdx].LastAction = "pass"
	r.seats[seatIdx].LastPlayed = nil
	r.seats[seatIdx].LastComboType = ""
	r.passStreak++
	nextSeat := (seatIdx + 1) % 3
	if r.passStreak >= 2 || nextSeat == r.lastPlaySeat {
		r.lastCombo = DDZCombo{Type: DDZHandInvalid}
		r.lastPlayCards = nil
		r.passStreak = 0
	}
	r.currentTurn = nextSeat
	r.turnDeadline = time.Now().Add(DDZTurnTimeoutSec * time.Second).UnixMilli()
}

func (h *BreakroomDDZHub) handleTrusteeshipLocked(userID int64, enabled bool) {
	rid := h.userRoom[userID]
	r := h.rooms[rid]
	if r == nil {
		return
	}
	seatIdx := h.findUserSeatLocked(r, userID)
	if seatIdx < 0 {
		return
	}
	r.seats[seatIdx].Trusteeship = enabled
	h.broadcastRoomStateLocked(r)
}

func (h *BreakroomDDZHub) settleMatchLocked(r *ddzRoom, winnerSeat int) {
	r.phase = DDZPhaseSettled
	r.currentTurn = -1
	landlordWon := winnerSeat == r.landlordSeat
	if landlordWon {
		r.winnerRole = "landlord"
		// Check Spring (春天): neither farmer played a single card
		spring := true
		for i := 0; i < 3; i++ {
			if i != r.landlordSeat && r.playCounts[i] > 0 {
				spring = false
			}
		}
		if spring {
			r.multiplier *= 2
		}
	} else {
		r.winnerRole = "farmers"
		if r.playCounts[r.landlordSeat] <= 1 {
			r.multiplier *= 2
		}
	}

	unit := r.baseScore * int64(r.multiplier)
	for i := 0; i < 3; i++ {
		var delta int64
		if i == r.landlordSeat {
			if landlordWon {
				delta = unit * 2
			} else {
				delta = -unit * 2
			}
		} else {
			if landlordWon {
				delta = -unit
			} else {
				delta = unit
			}
		}
		r.deltaBeans[i] = delta
		r.seats[i].Beans += delta
		if !r.seats[i].IsBot {
			prof := h.ensureProfileLocked(r.seats[i].UserID, r.seats[i].Nickname)
			prof.Games++
			prof.Beans += delta
			if delta > 0 {
				prof.Wins++
				prof.Streak++
				if prof.Streak > prof.BestStrk {
					prof.BestStrk = prof.Streak
				}
			} else {
				prof.Streak = 0
			}
			if prof.Beans < DDZMinFreeBeans {
				prof.Beans = DDZDefaultFreeBeans
			}
			r.seats[i].Beans = prof.Beans
		}
	}
}

func (h *BreakroomDDZHub) tickerLoop() {
	ticker := time.NewTicker(900 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		h.stepAutomatedTurns()
	}
}

func (h *BreakroomDDZHub) stepAutomatedTurns() {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now().UnixMilli()
	for _, r := range h.rooms {
		if r.phase != DDZPhaseBidding && r.phase != DDZPhasePlaying {
			continue
		}
		seatIdx := r.currentTurn
		if seatIdx < 0 || seatIdx > 2 {
			continue
		}
		seat := r.seats[seatIdx]
		shouldAuto := seat.IsBot || seat.Trusteeship || seat.Disconnected || now >= r.turnDeadline
		if !shouldAuto {
			continue
		}
		if r.phase == DDZPhaseBidding {
			bid := DDZAIDecideBid(seat.hand, r.highestBid)
			h.applyBidLocked(r, seatIdx, bid)
			h.broadcastRoomStateLocked(r)
		} else if r.phase == DDZPhasePlaying {
			prev := r.lastCombo
			allyLast := false
			if r.lastPlaySeat == -1 || r.lastPlaySeat == seatIdx {
				prev = DDZCombo{Type: DDZHandInvalid}
			} else if r.landlordSeat != seatIdx && r.lastPlaySeat != r.landlordSeat {
				allyLast = true
			}
			oppMin := 20
			for i := 0; i < 3; i++ {
				if i == seatIdx {
					continue
				}
				isOpp := (seatIdx == r.landlordSeat) || (i == r.landlordSeat)
				if isOpp && len(r.seats[i].hand) < oppMin {
					oppMin = len(r.seats[i].hand)
				}
			}
			cards := DDZAIChoosePlay(seat.hand, prev, allyLast, oppMin)
			if len(cards) == 0 {
				if prev.Type == DDZHandInvalid && len(seat.hand) > 0 {
					// Must lead a card; shed lowest single as fallback
					_ = h.applyPlayLocked(r, seatIdx, []int{seat.hand[len(seat.hand)-1]})
				} else {
					h.applyPassLocked(r, seatIdx)
				}
			} else {
				if err := h.applyPlayLocked(r, seatIdx, cards); err != nil {
					if prev.Type == DDZHandInvalid && len(seat.hand) > 0 {
						_ = h.applyPlayLocked(r, seatIdx, []int{seat.hand[len(seat.hand)-1]})
					} else {
						h.applyPassLocked(r, seatIdx)
					}
				}
			}
			h.broadcastRoomStateLocked(r)
			if r.phase == DDZPhaseSettled {
				h.broadcastLobbyLocked()
			}
		}
	}
}
