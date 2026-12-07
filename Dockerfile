# первый этап — компилируем Go-программу в отдельном "чистом" контейнере со сборочными инструментами
FROM golang:1.25-alpine AS builder

WORKDIR /app

# сначала копируем только go.mod/go.sum и качаем зависимости —
# так Docker закэширует этот шаг, и при изменении только кода (без новых зависимостей)
# пересборка будет намного быстрее, а не будет качать зависимости заново каждый раз
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o messenger .

# второй этап — берём голый минимальный образ и кладём туда только готовый бинарник.
# так финальный образ весит мегабайты, а не гигабайты (без всей сборочной начинки Go)
FROM alpine:latest

WORKDIR /app
COPY --from=builder /app/messenger .

EXPOSE 8080

CMD ["./messenger"]