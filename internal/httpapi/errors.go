package httpapi

import (
	"errors"
	"fmt"
	"net/http"
)

const (
	// DefaultInternalMessage — сообщение, возвращаемое клиенту при внутренних
	// ошибках сервера и неожиданных паниках, чтобы не раскрывать детали.
	DefaultInternalMessage = "Ошибка операции. Проверьте журнал сервера."

	// ErrMsgInvalidJSON — сообщение о синтаксически неверном JSON или
	// несоответствии типов полей в теле запроса.
	ErrMsgInvalidJSON = "Неверный формат запроса"

	// ErrMsgEmptyBody — сообщение о пустом теле запроса, когда ожидается JSON.
	ErrMsgEmptyBody = "Пустое тело запроса"

	// ErrMsgTrailingData — сообщение о лишних данных или втором JSON-значении
	// после основного объекта в теле запроса.
	ErrMsgTrailingData = "В теле запроса допускается только один JSON-объект"

	// ErrMsgBodyTooLarge — сообщение о превышении допустимого размера тела.
	ErrMsgBodyTooLarge = "Тело запроса превышает допустимый размер"
)

// Error представляет HTTP-ошибку со статусом и сообщением для клиента.
// Поле Err хранит исходную причину для журнала сервера и никогда не
// сериализуется в ответ клиенту.
type Error struct {
	Status  int
	Message string
	Err     error
}

// Error возвращает текст ошибки для журнала: пользовательское сообщение и,
// если причина задана, её описание через двоеточие.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch {
	case e.Message != "" && e.Err != nil:
		return e.Message + ": " + e.Err.Error()
	case e.Message != "":
		return e.Message
	case e.Err != nil:
		return e.Err.Error()
	default:
		return http.StatusText(e.Status)
	}
}

// Unwrap возвращает исходную причину ошибки для errors.Is и errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// HTTPStatus возвращает HTTP-статус ошибки, реализуя интерфейс StatusError.
func (e *Error) HTTPStatus() int {
	if e == nil {
		return http.StatusInternalServerError
	}
	return e.Status
}

// NewError создаёт HTTP-ошибку с указанным статусом и сообщением для клиента.
func NewError(status int, message string) *Error {
	return &Error{Status: status, Message: message}
}

// WrapError создаёт HTTP-ошибку с указанным статусом, безопасным сообщением
// для клиента и исходной причиной err для журнала. Если err равен nil,
// возвращает nil.
func WrapError(status int, message string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Status: status, Message: message, Err: err}
}

// StatusError реализуется ошибками, которые знают свой HTTP-статус.
// Текст Error() самой ошибки StatusError считается безопасным для клиента,
// а текст внешних обёрток fmt.Errorf("...: %w") в ответ не попадает.
type StatusError interface {
	error
	HTTPStatus() int
}

// ErrorMapper преобразует прикладную ошибку в HTTP-статус и сообщение для
// клиента. Возвращает ok == false, если ошибка не распознана маппером.
type ErrorMapper func(err error) (status int, message string, ok bool)

// MapError преобразует ошибку в HTTP-статус и безопасное сообщение для
// клиента с использованием маппинга по умолчанию (см. WriteError).
func MapError(err error) (status int, message string) {
	return mapError(err, nil)
}

// WriteError записывает ошибку в формате текущего API: text/plain;
// charset=utf-8, статус из ошибки и текст с завершающим переводом строки
// (через http.Error). Если ответ уже начат или err равен nil, запись не
// выполняется. Неизвестные ошибки превращаются в 500 с DefaultInternalMessage.
func WriteError(w http.ResponseWriter, err error, mappers ...ErrorMapper) {
	if err == nil || wroteHeader(w) {
		return
	}
	status, message := mapError(err, mappers)
	http.Error(w, message, status)
}

// mapError последовательно применяет пользовательские мапперы, затем ищет
// *Error, StatusError и *http.MaxBytesError, иначе возвращает ошибку 500.
func mapError(err error, mappers []ErrorMapper) (int, string) {
	if err == nil {
		return http.StatusOK, ""
	}
	for _, m := range mappers {
		if m == nil {
			continue
		}
		if status, message, ok := m(err); ok {
			return sanitizeError(status, message)
		}
	}
	var httpErr *Error
	if errors.As(err, &httpErr) {
		return sanitizeError(httpErr.Status, httpErr.Message)
	}
	var statusErr StatusError
	if errors.As(err, &statusErr) {
		return sanitizeError(statusErr.HTTPStatus(), statusErr.Error())
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return http.StatusRequestEntityTooLarge, ErrMsgBodyTooLarge
	}
	return http.StatusInternalServerError, DefaultInternalMessage
}

// sanitizeError проверяет корректность статуса и подставляет безопасное
// сообщение по умолчанию, если сообщение пустое или статус недопустим.
func sanitizeError(status int, message string) (int, string) {
	if status < 100 || status > 599 {
		return http.StatusInternalServerError, DefaultInternalMessage
	}
	if message != "" {
		return status, message
	}
	if status >= http.StatusInternalServerError {
		return status, DefaultInternalMessage
	}
	if text := http.StatusText(status); text != "" {
		return status, text
	}
	return status, fmt.Sprintf("Ошибка запроса (%d)", status)
}
