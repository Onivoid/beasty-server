// SPDX-License-Identifier: AGPL-3.0-or-later

// Package relay accepts sockets and forwards messages. It does not move a body.
package relay

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"beasty/server/internal/protocol"
	"beasty/server/internal/room"
	"beasty/server/internal/stats"
)

type Server struct {
	log    *slog.Logger
	book   *book
	peers  peers
	pepper string
	stats  stats.Store
}

func New(log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{log: log, book: newBook()}
}

// UseStats counts visits under an opaque key. A nil store or a failed write
// leaves the room running.
func (s *Server) UseStats(pepper string, store stats.Store) {
	s.pepper = pepper
	s.stats = store
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /rooms", s.create)
	mux.HandleFunc("GET /ws", s.serveWS)
	return mux
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	rm, err := s.book.create()
	if err != nil {
		s.event("", "room_create_failed")
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	s.event(rm.ID(), "room_created")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(struct {
		ID       string `json:"id"`
		Token    string `json:"token"`
		OwnerKey string `json:"ownerKey"`
	}{rm.ID(), rm.Token(), rm.OwnerKey()})
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{"localhost:*", "127.0.0.1:*"},
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(64 << 10)
	s.handle(r.Context(), conn)
}

func (s *Server) handle(ctx context.Context, conn *websocket.Conn) {
	defer conn.CloseNow()
	raw, err := readFirst(ctx, conn)
	if err != nil {
		return
	}
	join, err := protocol.DecodeJoin(raw)
	if err != nil {
		writeLink(&link{conn: conn}, protocol.Error(protocol.CodeBadMessage))
		return
	}
	rm := s.book.byToken(join.Token)
	if rm == nil {
		s.event("", "room_not_found")
		writeLink(&link{conn: conn}, protocol.Error(protocol.CodeRoomNotFound))
		return
	}
	claim := room.KeyMatches(rm.OwnerKey(), join.OwnerKey)
	player, rejoined, err := rm.Join(claim, room.Profile{
		Provider:    join.Provider,
		ProviderID:  join.ProviderID,
		DisplayName: join.DisplayName,
		AvatarURL:   join.AvatarURL,
	})
	if err != nil {
		s.event(rm.ID(), err.Error())
		writeLink(&link{conn: conn}, protocol.Error(codeOf(err)))
		return
	}
	ln := &link{conn: conn}
	gen := s.peers.add(rm.ID(), player.ID, ln)
	defer func() {
		if !s.peers.removeIf(rm.ID(), player.ID, gen) {
			return
		}
		rm.Detach(player.ID)
		if player.Owner {
			s.broadcast(rm, protocol.Presence(player.ID, protocol.PresencePause, ""), "")
			s.event(rm.ID(), "pause")
			return
		}
		s.broadcast(rm, protocol.Presence(player.ID, protocol.PresenceLeave, ""), "")
		s.event(rm.ID(), "leave")
	}()

	s.event(rm.ID(), "join")
	s.countVisit(rm, player.ID)
	writeLink(ln, protocol.Welcome(player.ID, rm.ID(), player.Owner, rm.Paused()))
	name := rm.Name(player.ID)
	if rejoined {
		s.broadcast(rm, protocol.Presence(player.ID, protocol.PresenceResume, name), player.ID)
	} else {
		s.broadcast(rm, protocol.Presence(player.ID, protocol.PresenceJoin, name), player.ID)
	}

	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return
		}
		s.onMessage(rm, player, ln, raw)
	}
}

func (s *Server) onMessage(rm *room.Room, player *room.Player, ln *link, raw []byte) {
	h, err := protocol.Decode(raw)
	if err != nil {
		writeLink(ln, protocol.Error(protocol.CodeBadMessage))
		return
	}
	switch h.Type {
	case protocol.TypeSnapshot:
		if err := rm.AdmitSnapshot(player.ID); err != nil {
			s.event(rm.ID(), "snapshot_rejected")
			writeLink(ln, protocol.Error(protocol.CodeNotOwner))
			return
		}
		s.broadcast(rm, raw, player.ID)
	case protocol.TypeObjectCmd:
		if err := rm.AdmitObject(player.ID); err != nil {
			writeLink(ln, protocol.Error(codeOf(err)))
			return
		}
		s.broadcast(rm, raw, player.ID)
	case protocol.TypeInput:
		if err := rm.AdmitInput(player.ID, time.Now()); err != nil {
			return
		}
		stamped, err := protocol.StampPlayer(raw, player.ID)
		if err != nil {
			return
		}
		s.sendTo(rm, rm.OwnerID(), stamped)
	case protocol.TypeKick:
		s.kick(rm, player, raw)
	case protocol.TypeLock:
		s.lock(rm, player, ln, raw)
	default:
		writeLink(ln, protocol.Error(protocol.CodeBadMessage))
	}
}

func (s *Server) kick(rm *room.Room, player *room.Player, raw []byte) {
	var body protocol.Kick
	if err := json.Unmarshal(raw, &body); err != nil || body.PlayerID == "" {
		s.sendTo(rm, player.ID, protocol.Error(protocol.CodeBadMessage))
		return
	}
	if err := rm.Kick(player.ID, body.PlayerID); err != nil {
		s.sendTo(rm, player.ID, protocol.Error(codeOf(err)))
		return
	}
	ln := s.peers.take(rm.ID(), body.PlayerID)
	if ln != nil {
		writeLink(ln, protocol.Error(protocol.CodeKicked))
	}
	s.broadcast(rm, protocol.Presence(body.PlayerID, protocol.PresenceLeave, ""), "")
	if ln != nil {
		ln.conn.CloseNow()
	}
	s.event(rm.ID(), "kick")
}

func (s *Server) lock(rm *room.Room, player *room.Player, ln *link, raw []byte) {
	var body protocol.Lock
	if err := json.Unmarshal(raw, &body); err != nil || body.Type != protocol.TypeLock {
		writeLink(ln, protocol.Error(protocol.CodeBadMessage))
		return
	}
	if err := rm.SetLocked(player.ID, body.Locked); err != nil {
		writeLink(ln, protocol.Error(codeOf(err)))
		return
	}
	s.event(rm.ID(), "lock")
}

func (s *Server) broadcast(rm *room.Room, payload []byte, except string) {
	for _, ln := range s.peers.others(rm.ID(), except) {
		writeLink(ln, payload)
	}
}

func (s *Server) sendTo(rm *room.Room, playerID string, payload []byte) {
	if ln := s.peers.one(rm.ID(), playerID); ln != nil {
		writeLink(ln, payload)
	}
}

func (s *Server) countVisit(rm *room.Room, playerID string) {
	if s.stats == nil {
		return
	}
	key := rm.SessionKey(playerID, s.pepper)
	if key == nil {
		return
	}
	if err := s.stats.Add(key, "visits", 1); err != nil {
		s.event(rm.ID(), "stats_failed")
	}
}

func (s *Server) event(roomID, event string) {
	if roomID == "" {
		s.log.Info("event", "event", event)
		return
	}
	s.log.Info("event", "room", roomID, "event", event)
}

func codeOf(err error) string {
	switch {
	case errors.Is(err, room.ErrRoomFull):
		return protocol.CodeRoomFull
	case errors.Is(err, room.ErrLocked):
		return protocol.CodeRoomLocked
	case errors.Is(err, room.ErrNotOwner):
		return protocol.CodeNotOwner
	case errors.Is(err, room.ErrOwnerPresent):
		return protocol.CodeOwnerPresent
	case errors.Is(err, room.ErrUnknown):
		return protocol.CodeBadMessage
	default:
		return protocol.CodeBadMessage
	}
}

func readFirst(ctx context.Context, conn *websocket.Conn) ([]byte, error) {
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, raw, err := conn.Read(read)
	return raw, err
}

type link struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func writeLink(ln *link, payload []byte) {
	ln.mu.Lock()
	defer ln.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = ln.conn.Write(ctx, websocket.MessageText, payload)
}

type slot struct {
	ln  *link
	gen uint64
}

type peers struct {
	mu    sync.Mutex
	rooms map[string]map[string]*slot
}

func (p *peers) add(roomID, playerID string, ln *link) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rooms == nil {
		p.rooms = map[string]map[string]*slot{}
	}
	if p.rooms[roomID] == nil {
		p.rooms[roomID] = map[string]*slot{}
	}
	next := uint64(1)
	if cur := p.rooms[roomID][playerID]; cur != nil {
		next = cur.gen + 1
	}
	p.rooms[roomID][playerID] = &slot{ln: ln, gen: next}
	return next
}

func (p *peers) removeIf(roomID, playerID string, gen uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	slots := p.rooms[roomID]
	cur := slots[playerID]
	if cur == nil || cur.gen != gen {
		return false
	}
	delete(slots, playerID)
	if len(slots) == 0 {
		delete(p.rooms, roomID)
	}
	return true
}

func (p *peers) take(roomID, playerID string) *link {
	p.mu.Lock()
	defer p.mu.Unlock()
	slots := p.rooms[roomID]
	cur := slots[playerID]
	if cur == nil {
		return nil
	}
	delete(slots, playerID)
	return cur.ln
}

func (p *peers) one(roomID, playerID string) *link {
	p.mu.Lock()
	defer p.mu.Unlock()
	cur := p.rooms[roomID][playerID]
	if cur == nil {
		return nil
	}
	return cur.ln
}

func (p *peers) others(roomID, except string) []*link {
	p.mu.Lock()
	defer p.mu.Unlock()
	slots := p.rooms[roomID]
	out := make([]*link, 0, len(slots))
	for id, cur := range slots {
		if id == except {
			continue
		}
		out = append(out, cur.ln)
	}
	return out
}

type book struct {
	mu    sync.Mutex
	byTok map[string]*room.Room
}

func newBook() *book {
	return &book{byTok: map[string]*room.Room{}}
}

func (b *book) create() (*room.Room, error) {
	rm, err := room.New()
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.byTok[rm.Token()] = rm
	b.mu.Unlock()
	return rm, nil
}

func (b *book) byToken(token string) *room.Room {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.byTok[token]
}
