package ws

import (
	"log"
	"sync"

	"github.com/gorilla/websocket"
)

// одно подключённое устройство: 
// кто это, 
// его WebSocket-соединение 
// и очередь исходящих сообщений
type Client struct {
	UserID string
	Conn *websocket.Conn
	Send chan []byte
}

// диспетчер, хранящий всех подключённых сейчас клиентов и умеющий пересылать им сообщения
type Hub struct {
	mtx sync.Mutex
	clients map[string]*Client // список всех кто сейчас онлайн (ключ это UserID, а значение - Client в которой его вебсокет соединение и канал Send для отправки)
}

// создаёт пустой hub без подключённых клиентов
func NewHub() *Hub {
	return &Hub{
		clients: make(map[string]*Client),
	}
}

// как только клиент подключился - 
// кладем его в мапу чтобы hub мог его найти.
// например, если нужно отправить сообщение пользователю Б,
// то hub должен найти его трубу (чтобы через нее написать).
// поэтому ему нужно будет посмотреть в мапу по ключу UserID

// регистрирует клиента; если под этим userID уже есть подключение — закрывает старое
func (h *Hub) Register(client *Client) {
	h.mtx.Lock()
	old, exists := h.clients[client.UserID] // cмотрим, есть ли уже кто-то под этим userID (old, exists)
	h.clients[client.UserID] = client // и сразу же ставим новое соединение на его место
	h.mtx.Unlock()

	if exists {
		old.Conn.Close() // закрываем старое соединение если оно реально было
	}
}

// убирает клиента из мапы, но только если это всё ещё то самое соединение,
// а не более новое, которое успело подключиться под тем же userID
func (h *Hub) Unregister(client *Client) {
	h.mtx.Lock()
	defer h.mtx.Unlock()
	if current, ok := h.clients[client.UserID]; ok && current == client {
		delete(h.clients, client.UserID)
	}
}


// ищем клиента в мапе по UserID (кому отправляем). 

// раньше client.Send <- message могла заблокироваться, если у клиента забился буфер (256 сообщений) —
// и тогда мьютекс не отпускался, и весь хаб вставал колом для остальных пользователей.
// теперь через select+default: если канал переполнен — не ждём, а сразу считаем клиента недоступным
// (сообщение не теряется, оно уже сохранено в базу и уйдёт при следующем подключении)
func (h *Hub) SendTo(userID string, message []byte) bool {
	h.mtx.Lock()
	defer h.mtx.Unlock()

	client, ok := h.clients[userID]
	if !ok {
		return false
	}

	select {
	case client.Send <- message:
		return true
	default:
		return false
	}
}

// бесконечно слушает, что присылает этот конкретный клиент, и передаёт прочитанное в onMessage
func (c *Client) ReadPump(hub *Hub, onMessage func(from string, msg []byte)) {
	defer func() {
		hub.Unregister(c)
		c.Conn.Close()
	}()

	for {
		_, msg, err := c.Conn.ReadMessage()
		if err != nil {
			log.Println("read error:", err)
			break
		}
		onMessage(c.UserID, msg)
	}
}

// бесконечно ждёт сообщения в канале Send этого клиента и реально отправляет их по сети
func (c *Client) WritePump() {
	defer c.Conn.Close()

	for msg := range c.Send {
		if err := c.Conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			log.Println("write error:", err)
			break
		}
	}
}