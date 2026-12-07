package storage

import (
	"context"
	"messanger/internal/models"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// обёртка над пулом соединений с базой, через неё идёт вся работа с Postgres
type Storage struct {
	db *pgxpool.Pool
}

// открывает пул соединений с базой по строке подключения
func NewStorage(ctx context.Context, connString string) (*Storage, error) {
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		return nil, err
	}
	return &Storage{db: pool}, nil
}

// сохраняет новое сообщение в базу
func (s *Storage) SaveMessage(ctx context.Context, msg *models.Message) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO messages (id, chat_id, from_user, text, created_at, delivered) 
		VALUES ($1, $2, $3, $4, $5, $6)`,
		msg.ID, msg.ChatID, msg.From, msg.Text, msg.CreatedAt, msg.Delivered,
	)
	return err
}

// достает последние сообщения конеретного чата - это и есть "история переписк".
// (до этого история была только "недоставленные", а теперь вся переписка чата).
// теперь нет проблемы что "не вижу историю с нового устройства"
func (s *Storage) GetChatMessages(ctx context.Context, chatID string, limit int) ([]models.Message, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, chat_id, from_user, text, created_at, delivered 
		FROM messages WHERE chat_id = $1 ORDER BY created_at DESC LIMIT $2`, chatID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []models.Message
	for rows.Next() {
		var m models.Message
		if err := rows.Scan(&m.ID, &m.ChatID, &m.From, &m.Text, &m.CreatedAt, &m.Delivered); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}

	// забираем последние N сообщений от новых к старым (DESC),
	// а показывать в чате нужно от старых к новым - разворачиваем
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return messages, nil
}

// помечает конкретное сообщение как доставленное,
// (до ТЗ-3 пока вызывается активно, так как нужен для статусов доставлено/прочитано)
func (s *Storage) MarkDelivered(ctx context.Context, msg *models.Message) error {
	_, err := s.db.Exec(ctx,
		`UPDATE messages SET delivered = true WHERE id = $1 and delivered = false`, msg.ID,
	)
	return err
}

// создает нового пользователя в базе (username должен быть уникален - это гарантирует schema.sql)
func (s *Storage) CreateUser(ctx context.Context, u *models.User) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO users (id, username, password) VALUES ($1, $2, $3)`,
		u.ID, u.Username, u.Password,
	)
	return err
}

// достает пользователя по username - нужно при логине, чтобы свериться с хэшем пароля
func (s *Storage) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	var u models.User
	err := s.db.QueryRow(ctx,
		`SELECT id, username, password FROM users WHERE username = $1`, username,
	).Scan(&u.ID, &u.Username, &u.Password)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// создает новый чат (саму "комнату", без участников, так как этим уже занимается отдельный метод)
func (s *Storage) CreateChat(ctx context.Context, c *models.Chat) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO chats (id, is_group, title, created_at) VALUES ($1, $2, $3, $4)`,
		c.ID, c.IsGroup, c.Title, c.CreatedAt,
	)
	return err
}

// добавляет человека в чат.
// если он там уже состоит - ON CONFLICT DO NOTHING (то есть просто ничего не делаем вместо падения с ошибкой)
func (s *Storage) AddChatMember(ctx context.Context, chatID, userID string) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO chat_members (chat_id, user_id, joined_at) VALUES ($1, $2, $3)
		ON CONFLICT (chat_id, user_id) DO NOTHING`,
		chatID, userID, time.Now(),
	)
	return err
}

// убирает человека из чата
func (s *Storage) RemoveChatMember(ctx context.Context, chatID, userID string) error {
	_, err := s.db.Exec(ctx,
		`DELETE FROM chat_members WHERE chat_id = $1 AND user_id = $2`,
		chatID, userID,
	)
	return err
}

// проверяет состоит ли человек в чате - используется для проверки прав
// (нельзя писать/добавлять/удалять в чужом чате)
func (s *Storage) IsChatMember(ctx context.Context, chatID, userID string) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM chat_members WHERE chat_id = $1 AND user_id = $2)`,
		chatID, userID,
	).Scan(&exists)
	return exists, err
}

// достаёт участников чата вместе с их username — GetChatMembers выше отдаёт только "сырые"
// ID (этого достаточно для рассылки сообщений), а фронту для отображения списка чатов
// и участников нужны ещё и человеческие имена
func (s *Storage) GetChatMembersDetailed(ctx context.Context, chatID string) ([]models.User, error) {
	rows, err := s.db.Query(ctx,
		`SELECT u.id, u.username FROM users u
		 JOIN chat_members cm ON cm.user_id = u.id
		 WHERE cm.chat_id = $1`, chatID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []models.User
	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Username); err != nil {
			return nil, err
		}
		members = append(members, u)
	}
	return members, nil
}

// достает всех участников чата.
// нужно, чтобы разослать сообщение всем сразу в группе
func (s *Storage) GetChatMembers(ctx context.Context, chatID string) ([]string, error) {
	rows, err := s.db.Query(ctx,
		`SELECT user_id FROM chat_members WHERE chat_id = $1`, chatID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		members = append(members, uid)
	}
	return members, nil
}

// достает список чатов, в которых состоит конкретный пользователь
// (то есть тот самый отображаемый список чатов на фронте)
func (s *Storage) GetUserChats(ctx context.Context, userID string) ([]models.Chat, error) {
	rows, err := s.db.Query(ctx,
		`SELECT c.id, c.is_group, c.title, c.created_at
		FROM chats c
		JOIN chat_members cm ON cm.chat_id = c.id
		WHERE cm.user_id = $1
		ORDER BY c.created_at DESC`, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chats []models.Chat
	for rows.Next() {
		var c models.Chat
		if err := rows.Scan(&c.ID, &c.IsGroup, &c.Title, &c.CreatedAt); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, nil
}
