# Messenger

Мессенджер на Go: обмен сообщениями в реальном времени через WebSocket, история в PostgreSQL.

## Что внутри
- регистрация и вход, пароли хранятся в виде bcrypt-хеша, авторизация по JWT
- личные и групповые чаты, добавление и удаление участников
- доставка сообщений через WebSocket, офлайн-сообщения хранятся в базе
- запуск целиком в Docker: multi-stage сборка и healthcheck у Postgres

## Запуск
Нужен Docker.

```bash
echo "JWT_SECRET=любая_длинная_строка" > .env
docker compose up --build
```

Сервер будет на http://localhost:8081, Postgres на порту 5433. Таблицы создаются автоматически из `internal/storage/schema.sql` при первом запуске на пустой базе.

Остановить и удалить данные: `docker compose down -v`

## Основные маршруты
`POST /register`, `POST /login`, `GET /users/lookup`, `/chats/create`, `/chats/list`, `/chats/members/add`, `/chats/members/remove`, `/chats/members/list`, WebSocket: `/ws?token=...`

## Структура
- `main.go`: точка входа и маршруты
- `internal/auth`: JWT и хеширование паролей
- `internal/handlers`: HTTP и WebSocket обработчики
- `internal/ws`: хаб подключённых клиентов
- `internal/storage`: работа с PostgreSQL и схема
- `web/index.html`: простой клиент
- `scheme.md`: описание архитектуры
