package httpapi

import (
	"io"
	"net/http"
)

// ContentTypeText — значение Content-Type для текстовых и ошибочных ответов,
// совместимое с http.Error и прежним API.
const ContentTypeText = "text/plain; charset=utf-8"

// WriteText записывает текстовый ответ с Content-Type text/plain; charset=utf-8
// без добавления перевода строки. При status == 0 используется 200 OK.
func WriteText(w http.ResponseWriter, status int, text string) error {
	w.Header().Set("Content-Type", ContentTypeText)
	w.WriteHeader(normalizeStatus(status))
	_, err := io.WriteString(w, text)
	return err
}

// WriteNoContent записывает пустой ответ 204 No Content без тела и заголовка
// Content-Type.
func WriteNoContent(w http.ResponseWriter) error {
	w.Header().Del("Content-Type")
	w.Header().Del("Content-Length")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// normalizeStatus подставляет 200 OK вместо нулевого статуса.
func normalizeStatus(status int) int {
	if status == 0 {
		return http.StatusOK
	}
	return status
}
