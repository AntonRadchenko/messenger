CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY,
    username TEXT UNIQUE NOT NULL,
    password TEXT NOT NULL
);


-- сам чат (типа комната). Личка и группа устроены одинаково.
-- Разница только в кол-ве участников и флаге is_group
CREATE TABLE IF NOT EXISTS chats (
    id UUID PRIMARY KEY,
    is_group BOOLEAN NOT NULL DEFAULT false,
    title TEXT, -- название группы для личных чатов не используется (NULL)
    created_at TIMESTAMP NOT NULL
);

-- участники чата - связка "многие ко многим".
-- одна и та же таблица одинаково обслуживает и личку (2 строки), и группу (N строк) - 
-- поэтому отдельных полец user1_id / user2_id в chats нет
CREATE TABLE IF NOT EXISTS chat_members (
    chat_id UUID NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    joined_at TIMESTAMP NOT NULL,
    PRIMARY KEY (chat_id, user_id)
);

CREATE TABLE IF NOT EXISTS messages (
    id UUID PRIMARY KEY,
    chat_id UUID NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    from_user UUID NOT NULL REFERENCES users(id),
    text TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    delivered BOOLEAN NOT NULL DEFAULT false -- пока не используется для фильтрации (см. ТЗ-3)
);

-- ускоряет главный запрос "дай мне последние сообщения этого чата"
CREATE INDEX IF NOT EXISTS idx_messages_chat_created ON messages (chat_id, created_at);

-- ускоряет "в каких чатах состоит этот пользователь"
CREATE INDEX IF NOT EXISTS idx_chat_members_user ON chat_members (user_id);