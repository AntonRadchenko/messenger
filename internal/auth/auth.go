package auth

import (
	"errors"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// секретный ключ для подписи токенов.
// берём из переменной окружения — хардкодить секрет в код нельзя,
// иначе он утечёт вместе с исходниками (например, если репозиторий станет публичным)
var jwtSecret = []byte(getSecret())

func getSecret() string {
	s := os.Getenv("JWT_SECRET")
	if s == "" {
		// заглушка только для локальной разработки, чтобы не падать сразу.
		// в проде переменная JWT_SECRET обязана быть задана явно
		return "dev-only-insecure-secret-change-me"
	}
	return s
}

const tokenTTL = 30 * 24 * time.Hour // токен живет 30 дней

// хешируем пароль перед сохранением в базу
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// сверяет введенный пароль с хэшем, который лежит в базе
func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// то что зашито в сам токен - чей и когда она истекает
// (структура токена)
type Claims struct {
	UserID string `json:"user_id"`
	jwt.RegisteredClaims
}

// создает подписанный токен для конкретного пользователя
func GenerateToken(userID string) (string, error) {
	claims := Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(tokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

// проверяет подпись и срок годности токена, возвращает userID если все ок
func ParseToken(tokenStr string) (string, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		return jwtSecret, nil
	})
	if err != nil || !token.Valid {
		return "", errors.New("invalid or expired token")
	}
	return claims.UserID, nil
}
