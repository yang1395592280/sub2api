package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var breakroomDDZWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  8192,
	WriteBufferSize: 8192,
	CheckOrigin: func(r *http.Request) bool {
		// Authentication is enforced by JWTAuthMiddleware prior to upgrade.
		return true
	},
}

func resolveDDZDisplayName(c *gin.Context, userID int64) string {
	if nick := strings.TrimSpace(c.Query("nickname")); nick != "" {
		if len([]rune(nick)) > 16 {
			return string([]rune(nick)[:16])
		}
		return nick
	}
	return fmt.Sprintf("牌友%d", userID%10000)
}

// HandleBreakroomDDZProfile returns the player's free beans & recent match stats.
func HandleBreakroomDDZProfile(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	prof := service.DefaultBreakroomDDZHub().GetProfile(subject.UserID, resolveDDZDisplayName(c, subject.UserID))
	response.Success(c, prof)
}

// HandleBreakroomDDZWebSocket upgrades an authenticated user connection to the
// server-authoritative Dou Dizhu room & lobby hub.
func HandleBreakroomDDZWebSocket(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}

	conn, err := breakroomDDZWSUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	hub := service.DefaultBreakroomDDZHub()
	sendCh, cleanup := hub.RegisterConn(subject.UserID, resolveDDZDisplayName(c, subject.UserID))
	defer cleanup()

	done := make(chan struct{})
	go func() {
		defer close(done)
		pingTicker := time.NewTicker(25 * time.Second)
		defer pingTicker.Stop()
		for {
			select {
			case msg, open := <-sendCh:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if !open {
					_ = conn.WriteMessage(websocket.CloseMessage, []byte{})
					return
				}
				if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
					return
				}
			case <-pingTicker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	conn.SetReadLimit(32 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))
		return nil
	})

	for {
		mt, payload, err := conn.ReadMessage()
		if err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))
		if mt == websocket.TextMessage && len(payload) > 0 {
			hub.HandleClientMessage(subject.UserID, payload)
		}
	}
	<-done
}
