package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// ContentTypeJSON — значение Content-Type для успешных JSON-ответов,
// совместимое с прежним форматом API.
const ContentTypeJSON = "application/json"

// DecodeJSON читает тело запроса как один JSON-объект в v. При maxBytes > 0
// тело дополнительно ограничивается через http.MaxBytesReader; при maxBytes <= 0
// ограничение внутри функции не задаётся (его может задать middleware LimitBody).
//
// Возвращает ошибку *Error со статусом:
//   - 400 и ErrMsgEmptyBody для пустого или состоящего из пробелов тела;
//   - 400 и ErrMsgInvalidJSON для синтаксических ошибок и несовпадения типов;
//   - 400 и ErrMsgTrailingData при лишних данных или втором JSON-значении;
//   - 413 и ErrMsgBodyTooLarge при превышении лимита размера тела;
//   - 500 при ошибке программиста (nil или неуказатель в v).
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) error {
	if v == nil {
		return WrapError(http.StatusInternalServerError, DefaultInternalMessage, errors.New("httpapi: DecodeJSON: nil target"))
	}
	if r == nil || r.Body == nil {
		return NewError(http.StatusBadRequest, ErrMsgEmptyBody)
	}
	body := r.Body
	if maxBytes > 0 {
		body = http.MaxBytesReader(unwrapWriter(w), body, maxBytes)
	}
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return NewError(http.StatusBadRequest, ErrMsgEmptyBody)
		}
		return classifyDecodeError(err)
	}
	var extra any
	if err := dec.Decode(&extra); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		if isBodyTooLarge(err) {
			return WrapError(http.StatusRequestEntityTooLarge, ErrMsgBodyTooLarge, err)
		}
		return WrapError(http.StatusBadRequest, ErrMsgTrailingData, err)
	}
	return NewError(http.StatusBadRequest, ErrMsgTrailingData)
}

// WriteJSON сериализует v в JSON с завершающим переводом строки (как
// json.Encoder.Encode) и записывает ответ с Content-Type application/json.
// При status == 0 используется 200 OK. Сначала выполняется кодирование в
// буфер: если оно не удалось, в ResponseWriter ничего не записывается, а
// возвращается внутренняя ошибка 500 без деталей для клиента.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		return WrapError(http.StatusInternalServerError, DefaultInternalMessage, err)
	}
	w.Header().Set("Content-Type", ContentTypeJSON)
	w.WriteHeader(normalizeStatus(status))
	_, err := w.Write(buf.Bytes())
	return err
}

// classifyDecodeError отличает превышение лимита тела и ошибки неверного
// целевого типа от ошибок разбора JSON, вызванных клиентом.
func classifyDecodeError(err error) error {
	if isBodyTooLarge(err) {
		return WrapError(http.StatusRequestEntityTooLarge, ErrMsgBodyTooLarge, err)
	}
	var invalid *json.InvalidUnmarshalError
	if errors.As(err, &invalid) {
		return WrapError(http.StatusInternalServerError, DefaultInternalMessage, err)
	}
	return WrapError(http.StatusBadRequest, ErrMsgInvalidJSON, err)
}

// isBodyTooLarge сообщает, содержит ли цепочка ошибок *http.MaxBytesError.
func isBodyTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}
