package handlers

import (
	"context"
	"encoding/json"
	"log"
	"messanger/internal/auth"
	"messanger/internal/models"
	"messanger/internal/storage"
	"messanger/internal/ws"
	"net/http"
	"strings"

	"github.com/gorilla/websocket"
)

// поднимаем обычный HTTP-запрос до WebSocket-соединения
var upgrader = websocket.Upgrader{
	// разрешим подключение с любых сайтов (пока только для теста)
	// (то есть сервер примет запрос с любого веб-приложения в интернете)
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// связывает вместе hub и storage, чтобы обработчики могли ими пользоваться
type Handler struct {
	Hub     *ws.Hub
	Storage *storage.Storage
}

// создаёт Handler с готовыми ссылками на hub и storage
func NewHandler(hub *ws.Hub, s *storage.Storage) *Handler {
	return &Handler{
		Hub:     hub,
		Storage: s,
	}
}

// фомрат запроса на регистрацию/логин - одинаковый для обоих
type authRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// формат ответа с токеном
type authResponse struct {
	Token    string `json:"token"`
	UserID   string `json:"user_id"`
	Username string `json:"username"`
}

// POST /register - создает нового пользователя
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}
	if req.Username == "" || req.Password == "" {
		http.Error(w, "username and password are required", http.StatusBadRequest)
		return
	}

	hashed, err := auth.HashPassword(req.Password)
	if err != nil {
		log.Println("hash error:", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	user := models.NewUser(req.Username, hashed)

	ctx := context.Background()
	if err := h.Storage.CreateUser(ctx, user); err != nil {
		// сюда попадем в том числе если username уже занят (UNIQUE constraint из schema.sql)
		log.Println("create user error:", err)
		http.Error(w, "username already taken or invalid", http.StatusConflict)
		return
	}

	token, err := auth.GenerateToken(user.ID)
	if err != nil {
		log.Println("token error:", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, authResponse{Token: token, UserID: user.ID, Username: user.Username})
}

// POST /login - проверяет пароль и выдает токен
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req authRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}

	ctx := context.Background()
	user, err := h.Storage.GetUserByUsername(ctx, req.Username)
	if err != nil {
		// намеренно не уточняем "юзер не найден" отдельно от "пароль неверный",
		// иначе злоумышленник по ответу сервера может перебором узнавать, какие username вообще существуют
		http.Error(w, "invalid username or password", http.StatusUnauthorized)
		return
	}

	if !auth.CheckPassword(user.Password, req.Password) {
		http.Error(w, "invalid username or password", http.StatusUnauthorized)
		return
	}

	token, err := auth.GenerateToken(user.ID)
	if err != nil {
		log.Println("token error:", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, authResponse{Token: token, UserID: user.ID, Username: user.Username})
}

// GET /users/lookup?username=... — находит собеседника по имени, чтобы можно
// было начать переписку. Требует токен (см. requireAuth), иначе кто угодно
// смог бы перебором узнавать, какие username вообще зарегистрированы

// если кратко:
// "найди мне человека по имени"
func (h *Handler) LookupUser(w http.ResponseWriter, r *http.Request) {
	_, ok := h.requireAuth(w, r)
	if !ok {
		return // requireAuth уже написал ответ с ошибкой
	}

	username := r.URL.Query().Get("username")
	if username == "" {
		http.Error(w, "username is required", http.StatusBadRequest)
		return
	}

	ctx := context.Background()
	user, err := h.Storage.GetUserByUsername(ctx, username)
	if err != nil {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}

	// специально не возвращаем password/hash — отдаём только то, что нужно клиенту
	writeJSON(w, map[string]string{"id": user.ID, "username": user.Username})
}

// проверяет заголовок Authorization: Bearer <token> для обычных HTTP-запросов
// (в отличие от WebSocket, тут браузер умеет слать кастомные заголовки, поэтому
// не приходится городить токен в query, как для /ws)

// если кратко:
// "но сначала докажи, что ты сам залогинен, прежде чем я тебе что-то отвечу"
func (h *Handler) requireAuth(w http.ResponseWriter, r *http.Request) (string, bool) {
	authHeader := r.Header.Get("Authorization")
	tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
	if tokenStr == "" || tokenStr == authHeader {
		http.Error(w, "authorization header is required", http.StatusUnauthorized)
		return "", false
	}

	userID, err := auth.ParseToken(tokenStr)
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return "", false
	}

	return userID, true
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// -------- чаты ---------

type createChatRequest struct {
	IsGroup   bool     `json:"is_group"`
	Title     string   `json:"title"`
	MemberIDs []string `json:"member_ids"` // создатель добавляется автоматически (то есть вручную его добавлять не нужно)
}

// POST /chats/create — создаёт чат (личку или группу) и сразу добавляет участников.
// Для личного чата (is_group=false) member_ids должен содержать ровно одного человека —
// личка это буквально "чат с двумя участниками", больше или меньше не имеет смысла
func (h *Handler) CreateChat(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireAuth(w, r)
	if !ok {
		return
	}

	var req createChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}

	if !req.IsGroup && len(req.MemberIDs) != 1 {
		http.Error(w, "private chat requires exactly one other member", http.StatusBadRequest)
		return
	}
	if len(req.MemberIDs) == 0 {
		http.Error(w, "at least one member is required", http.StatusBadRequest)
		return
	}

	chat := models.NewChat(req.IsGroup, req.Title)

	ctx := context.Background()
	if err := h.Storage.CreateChat(ctx, chat); err != nil {
		log.Println("create chat error:", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// создатель - тоже участник чата (добавляем его вместе с остальными)
	allMembers := append(req.MemberIDs, userID)
	for _, memberID := range allMembers {
		if err := h.Storage.AddChatMember(ctx, chat.ID, memberID); err != nil {
			log.Println("add member error:", err)
			http.Error(w, "failed to add member", http.StatusInternalServerError)
			return
		}
	}

	writeJSON(w, chat)
}

// GET /chats/list — список чатов текущего пользователя (замена костыля "введи username")
// GET /chats/members/list?chat_id=... — список участников чата с их именами.
// Нужен фронту, чтобы показать "с кем этот чат" и управлять составом группы
func (h *Handler) GetChatMembersList(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireAuth(w, r)
	if !ok {
		return
	}

	chatID := r.URL.Query().Get("chat_id")
	if chatID == "" {
		http.Error(w, "chat_id is required", http.StatusBadRequest)
		return
	}

	ctx := context.Background()

	// смотреть участников можно только тем, кто сам состоит в чате
	isMember, err := h.Storage.IsChatMember(ctx, chatID, userID)
	if err != nil || !isMember {
		http.Error(w, "you are not a member of this chat", http.StatusForbidden)
		return
	}

	members, err := h.Storage.GetChatMembersDetailed(ctx, chatID)
	if err != nil {
		log.Println("get members error:", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// собираем вручную, без пароля (даже хэшированного) — фронту он не нужен
	result := make([]map[string]string, 0, len(members))
	for _, m := range members {
		result = append(result, map[string]string{"id": m.ID, "username": m.Username})
	}

	writeJSON(w, result)
}

// GET /chats/list — список чатов текущего пользователя (замена костыля "введи username")
func (h *Handler) GetChats(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireAuth(w, r)
	if !ok {
		return
	}

	ctx := context.Background()
	chats, err := h.Storage.GetUserChats(ctx, userID)
	if err != nil {
		log.Println("get chats error:", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	writeJSON(w, chats)
}

type memberRequest struct {
	ChatID string `json:"chat_id"`
	UserID string `json:"user_id"`
}

// POST /chats/members/add — добавить участника в чат.
// Добавлять может только тот, кто сам уже состоит в этом чате —
// иначе кто угодно, зная chat_id, мог бы дописывать себя в чужие переписки
func (h *Handler) AddChatMember(w http.ResponseWriter, r *http.Request) {
	requesterID, ok := h.requireAuth(w, r)
	if !ok {
		return
	}

	var req memberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}

	ctx := context.Background()
	isMember, err := h.Storage.IsChatMember(ctx, req.ChatID, requesterID)
	if err != nil || !isMember {
		http.Error(w, "you are not a member of this chat", http.StatusForbidden)
		return
	}

	if err := h.Storage.AddChatMember(ctx, req.ChatID, req.UserID); err != nil {
		log.Println("add member error:", err)
		http.Error(w, "failed to add member", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// POST /chats/members/remove — убрать участника из чата (та же проверка прав, что и выше)
func (h *Handler) RemoveChatMember(w http.ResponseWriter, r *http.Request) {
	requesterID, ok := h.requireAuth(w, r)
	if !ok {
		return
	}

	var req memberRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}

	ctx := context.Background()
	isMember, err := h.Storage.IsChatMember(ctx, req.ChatID, requesterID)
	if err != nil || !isMember {
		http.Error(w, "you are not a member of this chat", http.StatusForbidden)
		return
	}

	if err := h.Storage.RemoveChatMember(ctx, req.ChatID, req.UserID); err != nil {
		log.Println("remove member errro:", err)
		http.Error(w, "failed to remove member", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// -------- веб сокет ---------

// точка входа куда стучится клиент чтобы открыть WebSocket
func (h *Handler) ServeWS(w http.ResponseWriter, r *http.Request) {
	// вместо голого user_id читаем подписанный токен
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		http.Error(w, "token is required", http.StatusUnauthorized)
		return
	}

	// достаем userID из токена (а не доверяем тому, что прислал клиент напрямую)
	userID, err := auth.ParseToken(tokenStr)
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}

	// реально переключаем HTTP-соединение на WebSocket
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("upgrade error:", err)
		return
	}

	// создаем клиент с этим соединением
	client := &ws.Client{
		UserID: userID,
		Conn:   conn,
		Send:   make(chan []byte, 256),
	}

	// регистрируем клиента в hub (в мапу)
	h.Hub.Register(client)
	log.Println("client connected:", userID)

	ctx := context.Background()

	// сначала узнаем в каких чатах состоит человек, а потом
	// для каждого чата подгружаем его историю
	// (так фронт получает полную картину своих переписок при подключении)
	chats, err := h.Storage.GetUserChats(ctx, userID)
	if err != nil {
		log.Println("get chats error:", err)
		h.Hub.Unregister(client)
		conn.Close()
		return
	}

	const historyLimit = 50 // лимит сообщений, которые подгружать на чат при заходе
	for _, chat := range chats {
		messages, err := h.Storage.GetChatMessages(ctx, chat.ID, historyLimit)
		if err != nil {
			log.Println("get chat messages error:", err)
			continue // одна сломанная выборка не должна рушить все подключение целиком
		}
		for _, m := range messages {
			payload, _ := json.Marshal(m)
			client.Send <- payload
		}
	}

	// запускаем 2 процесса слежения за клиентом (в отдельных горутинах)
	go client.WritePump()
	go client.ReadPump(h.Hub, h.onMessage)
}

// вызывается при получении нового сообщения от клиента:
// проверяет права, сохраняет в базу и рассылает всем участникам чата, кто сейас онлайн
func (h *Handler) onMessage(from string, raw []byte) {
	var incoming models.IncomingMessage
	// разбираем присланные байты как JSON в структуру IncomingMessage
	if err := json.Unmarshal(raw, &incoming); err != nil {
		log.Println("bad message format:", err)
		return
	}

	ctx := context.Background()

	// проверяем что отправитель реально состоит в данном чате -
	// иначе кто угодно, зная chat_id мог бы писать в чужие переписки
	isMember, err := h.Storage.IsChatMember(ctx, incoming.ChatID, from)
	if err != nil || !isMember {
		log.Println("rejected: not a chat member:", from, incoming.ChatID)
		return
	}
	// создаем полноценный объект Message
	msg := models.NewMessage(from, incoming.ChatID, incoming.Text)

	// сохраняем в базу (в любом случае)
	if err := h.Storage.SaveMessage(ctx, msg); err != nil {
		log.Println("save error:", err)
		return
	}

	// достаем всех участников чата и рассылаем каждому, кто сейчас онлайн
	members, err := h.Storage.GetChatMembers(ctx, incoming.ChatID)
	if err != nil {
		log.Println("get members error:", err)
		return
	}

	// превращаем сообщение обратно в JSON-байты для ответа получателю
	payload, _ := json.Marshal(msg)
	for _, memberID := range members {
		if memberID == from {
			continue // не шлем отправителю его же сообщение обрано (он уже видит его у себя локально)
		}
		h.Hub.SendTo(memberID, payload)
	}
}
