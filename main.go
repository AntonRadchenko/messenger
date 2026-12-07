package main

import (
	"context"
	"log"
	"messanger/internal/handlers"
	"messanger/internal/storage"
	"messanger/internal/ws"
	"net/http"
	"os"
)

// точка входа: связывает все части вместе и запускает HTTP-сервер
func main() {
	ctx := context.Background()

	// строка подключения к базе теперь берётся из окружения (DATABASE_URL) —
	// внутри docker-compose это будет "postgres:5432", а не "localhost:5433".
	// оставляем локальный fallback на случай запуска "go run main.go" без Docker
	connDB := os.Getenv("DATABASE_URL")
	if connDB == "" {
		connDB = "postgres://messenger:messenger@localhost:5433/messenger?sslmode=disable"
	}

	// порт тоже из окружения — в docker-compose он будет 8080, но так гибче
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// открываем пул соединений с базой
	store, err := storage.NewStorage(ctx, connDB)
	if err != nil {
		log.Fatal("failed to connect to db:", err)
	}

	// создаем хаб (общий список подключенных клиентов)
	hub := ws.NewHub()
	// собираем handler, дав ему ссылки на hub и storage
	h := handlers.NewHandler(hub, store)

	// когда клиент стучится на /ws — вызываем ServeWS, чтобы поднять его до WebSocket
	http.HandleFunc("/ws", h.ServeWS)

	// авторизация
	http.HandleFunc("/register", withCORS(h.Register))
	http.HandleFunc("/login", withCORS(h.Login))
	http.HandleFunc("/users/lookup", withCORS(h.LookupUser))

	// чаты
	http.HandleFunc("/chats/create", withCORS(h.CreateChat))
	http.HandleFunc("/chats/list", withCORS(h.GetChats))
	http.HandleFunc("/chats/members/add", withCORS(h.AddChatMember))
	http.HandleFunc("/chats/members/remove", withCORS(h.RemoveChatMember))
	http.HandleFunc("/chats/members/list", withCORS(h.GetChatMembersList))

	log.Println("server started on :" + port)

	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}

// withCORS разрешает браузеру делать fetch-запросы к серверу с другого домена
// (например, index.html открыт локально, а сервер — на удалённом хосте).
// У WebSocket своя защита через CheckOrigin в handlers.go, а обычным HTTP-роутам
// эти заголовки нужны отдельно — без них браузер молча заблокирует запрос
// ещё до того, как он дойдёт до сервера
func withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, ngrok-skip-browser-warning")

		if r.Method == http.MethodOptions {
			// браузер перед "настоящим" запросом иногда шлёт preflight OPTIONS —
			// на него достаточно просто ответить 200 без тела
			w.WriteHeader(http.StatusOK)
			return
		}

		next(w, r)
	}
}

// смотри, щас тестировал: есть такие 2 вопроса:

// 1) проблема/баг

// вот один человек создает группу и пишет в нее сразу что то.



// во втором окне уже когда открыта сессия другого человека, он открывает эту группу и видит собщения (и то почему то самого первого нет, это тоже микропроблема).



// НО! если мы заходим на третий акк (на один из тех кого добавили в эту группу) и он зайдет в эту группу, то там она почему то будет пустая и в ней нет истории сообщений.



// причем это странно работает. типа я потом на этом юзере перезагружу страницу и все покажется. тогда почему не сразу было как только я зашел под этим пользователем



// скажи мне четко в чем именно проблема может быть в коде или в логике



// 2) вопрос

// как мы там с тобой запускали мессенджер еще на первом тз? типа netify ссылка была у нас и оно нормально работало с ngrok?