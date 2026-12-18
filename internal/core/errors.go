package core

import (
	"errors"
	"fmt"

	"github.com/lib/pq/pqerror"
)

const (
	// ErrMsgInternal — сообщение, возвращаемое клиенту при внутренних ошибках
	// сервера (5xx), чтобы не раскрывать детали инфраструктуры и SQL-запросов.
	// Совпадает с httpapi.DefaultInternalMessage.
	ErrMsgInternal = "Ошибка операции. Проверьте журнал сервера."

	// ErrMsgConflict — сообщение для ошибок конфликта данных (409): нарушение
	// уникальности или исключения, сбой сериализации либо взаимоблокировка.
	ErrMsgConflict = "Конфликт данных. Проверьте уникальность и обновите список."

	// ErrMsgBadRequest — сообщение для ошибок неверного запроса (400):
	// нарушение внешних ключей, проверок NOT NULL/CHECK или формата значений.
	ErrMsgBadRequest = "Проверьте значения полей и связи со справочниками"
)

// sqlStateError реализуется ошибками PostgreSQL (в частности, *pq.Error),
// которые предоставляют пятисимвольный код SQLSTATE.
type sqlStateError interface {
	error
	SQLState() string
}

// Problem — прикладная ошибка с HTTP-статусом Code и безопасным сообщением
// для клиента Msg. Поле Err хранит исходную причину для серверного
// журналирования и проверок errors.Is/errors.As; её текст не включается в
// Error(), чтобы внутренние детали не попадали в HTTP-ответ.
//
// Problem реализует error и интерфейс httpapi.StatusError (HTTPStatus),
// поэтому httpapi.MapError и httpapi.WriteError преобразуют её в ответ
// text/plain со статусом Code и текстом Msg без импорта net/http в core.
type Problem struct {
	Code int
	Msg  string
	Err  error
}

// Error возвращает безопасное для клиента сообщение об ошибке (Msg).
// Если Msg пусто, возвращает ErrMsgInternal для статусов 5xx и некорректных
// кодов либо общее сообщение с кодом статуса для остальных кодов.
func (p Problem) Error() string {
	_, msg := sanitizeStatus(p.Code, p.Msg)
	return msg
}

// HTTPStatus возвращает HTTP-статус ошибки, реализуя контракт
// httpapi.StatusError. Некорректный код (вне 100..599) заменяется на 500.
func (p Problem) HTTPStatus() int {
	code, _ := sanitizeStatus(p.Code, p.Msg)
	return code
}

// Unwrap возвращает исходную причину Err для errors.Is и errors.As.
func (p Problem) Unwrap() error {
	return p.Err
}

// As позволяет извлекать ошибку через errors.As как в значение Problem,
// так и в указатель *Problem независимо от того, как была возвращена ошибка.
func (p Problem) As(target any) bool {
	switch t := target.(type) {
	case *Problem:
		*t = p
		return true
	case **Problem:
		*t = &p
		return true
	default:
		return false
	}
}

// MapError преобразует прикладную ошибку Problem или ошибку PostgreSQL
// (включая обёрнутые через fmt.Errorf("...: %w")) в HTTP-статус и безопасное
// сообщение для клиента. Сигнатура совместима с httpapi.ErrorMapper.
// Для нераспознанных ошибок возвращает ok == false, чтобы вызывающий слой
// мог применить собственную обработку (например, 413 или 500 по умолчанию).
func MapError(err error) (status int, message string, ok bool) {
	if err == nil {
		return 0, "", false
	}
	var pp *Problem
	if errors.As(err, &pp) {
		if pp == nil {
			return 500, ErrMsgInternal, true
		}
		status, message := sanitizeStatus(pp.Code, pp.Msg)
		return status, message, true
	}
	var se sqlStateError
	if errors.As(err, &se) {
		p := problemFromSQLState(se.SQLState(), err)
		return p.Code, p.Msg, true
	}
	return 0, "", false
}

// ToProblem нормализует любую ошибку в Problem:
//   - nil превращается в нулевой Problem{};
//   - Problem и *Problem сохраняют свой статус и сообщение (с проверкой кода);
//   - ошибки PostgreSQL (*pq.Error и другие реализации SQLState() string,
//     включая обёрнутые) преобразуются по SQLSTATE в 409, 400 или 500;
//   - остальные ошибки преобразуются в 500 с ErrMsgInternal без утечки деталей.
//
// Исходная ошибка сохраняется в поле Err возвращаемого Problem (если это не
// был Problem напрямую) и доступна через Unwrap/errors.Is/errors.As.
func ToProblem(err error) Problem {
	if err == nil {
		return Problem{}
	}
	switch v := err.(type) {
	case Problem:
		return sanitizeProblem(v)
	case *Problem:
		if v == nil {
			return Problem{Code: 500, Msg: ErrMsgInternal, Err: err}
		}
		return sanitizeProblem(*v)
	}
	var pp *Problem
	if errors.As(err, &pp) {
		if pp == nil {
			return Problem{Code: 500, Msg: ErrMsgInternal, Err: err}
		}
		p := sanitizeProblem(*pp)
		p.Err = err
		return p
	}
	var se sqlStateError
	if errors.As(err, &se) {
		return problemFromSQLState(se.SQLState(), err)
	}
	return Problem{Code: 500, Msg: ErrMsgInternal, Err: err}
}

// FromError возвращает nil, если err равен nil, иначе нормализует ошибку
// через ToProblem и возвращает её как error.
func FromError(err error) error {
	if err == nil {
		return nil
	}
	return ToProblem(err)
}

// FromPanic преобразует значение, полученное из recover(), в Problem.
// Поддерживает Problem, *Problem, error (включая ошибки PostgreSQL) и
// произвольные значения (строки, числа), текст которых сохраняется только
// в Err для журнала, а клиент получает ErrMsgInternal со статусом 500.
// Для x == nil возвращает нулевой Problem{}.
func FromPanic(x any) Problem {
	switch v := x.(type) {
	case nil:
		return Problem{}
	case Problem:
		return ToProblem(v)
	case *Problem:
		return ToProblem(v)
	case error:
		return ToProblem(v)
	default:
		return Problem{Code: 500, Msg: ErrMsgInternal, Err: fmt.Errorf("%v", v)}
	}
}

// sanitizeProblem проверяет код и сообщение существующего Problem.
func sanitizeProblem(p Problem) Problem {
	p.Code, p.Msg = sanitizeStatus(p.Code, p.Msg)
	return p
}

// sanitizeStatus проверяет диапазон HTTP-статуса и подставляет безопасное
// сообщение по умолчанию, если msg пусто.
func sanitizeStatus(code int, msg string) (int, string) {
	if code < 100 || code > 599 {
		return 500, ErrMsgInternal
	}
	if msg != "" {
		return code, msg
	}
	if code >= 500 {
		return code, ErrMsgInternal
	}
	return code, fmt.Sprintf("Ошибка запроса (%d)", code)
}

// problemFromSQLState сопоставляет код SQLSTATE PostgreSQL прикладной ошибке:
// уникальность/исключение (23505, 23P01), сбой сериализации (40001) и
// взаимоблокировка (40P01) → 409; нарушение связей и проверок целостности
// (23001, 23502, 23503, 23514) и ошибки формата данных класса 22 → 400;
// все остальные коды → 500 без раскрытия текста ошибки БД клиенту.
func problemFromSQLState(state string, cause error) Problem {
	switch pqerror.Code(state) {
	case pqerror.UniqueViolation,
		pqerror.ExclusionViolation,
		pqerror.TRSerializationFailure,
		pqerror.TRDeadlockDetected:
		return Problem{Code: 409, Msg: ErrMsgConflict, Err: cause}
	case pqerror.RestrictViolation,
		pqerror.NotNullViolation,
		pqerror.ForeignKeyViolation,
		pqerror.CheckViolation,
		pqerror.InvalidTextRepresentation,
		pqerror.StringDataRightTruncation,
		pqerror.NumericValueOutOfRange,
		pqerror.InvalidDatetimeFormat,
		pqerror.DatetimeFieldOverflow,
		pqerror.CharacterNotInRepertoire,
		pqerror.InvalidBinaryRepresentation,
		pqerror.BadCopyFileFormat,
		pqerror.UntranslatableCharacter,
		pqerror.NonstandardUseOfEscapeCharacter:
		return Problem{Code: 400, Msg: ErrMsgBadRequest, Err: cause}
	default:
		return Problem{Code: 500, Msg: ErrMsgInternal, Err: cause}
	}
}
