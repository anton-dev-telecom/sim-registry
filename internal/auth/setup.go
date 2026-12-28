package auth

import (
	"context"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// setupRequiredSQL проверяет оба условия первичной настройки одним запросом:
// app_settings['setup_completed'] не равен 'true' (включая отсутствие строки)
// и таблица staff пуста.
const setupRequiredSQL = "SELECT COALESCE((SELECT value FROM app_settings WHERE key='setup_completed'), '') <> 'true' AND NOT EXISTS(SELECT 1 FROM staff)"

// SetupInput — параметры первичной настройки: логин и пароль первого
// администратора и IP клиента для журнала аудита.
type SetupInput struct {
	Login    string
	Password string
	IP       string
}

// SetupRequired сообщает, требуется ли первичная настройка. Возвращает true,
// только если app_settings['setup_completed'] не равен 'true' и таблица staff
// пуста. Ошибки БД нормализуются через core.ToProblem.
func (s Service) SetupRequired(ctx context.Context) (bool, error) {
	var required bool
	if err := s.db().QueryRowContext(ctx, setupRequiredSQL).Scan(&required); err != nil {
		return false, core.ToProblem(err)
	}
	return required, nil
}

// CreateInitialAdmin атомарно создаёт первого администратора с произвольным
// логином и завершает первичную настройку. Логин нормализуется через
// normalizeLogin (400 «Проверьте логин»), пароль проверяется и хешируется
// через newPass до открытия транзакции. В одной транзакции core.InTx берётся
// advisory-блокировка 319127 (общая с SaveUser), повторно проверяется условие
// первичной настройки, вставляется сотрудник с ролью «Администратор», пустым
// подразделением, enabled=true и directory=false, устанавливается
// app_settings['setup_completed']='true' и записывается аудит «Первичная настройка».
// Если настройка уже выполнена или staff не пуста, возвращается
// 409 «Первичная настройка уже выполнена» и транзакция откатывается.
func (s Service) CreateInitialAdmin(ctx context.Context, in SetupInput) error {
	login, ok := normalizeLogin(in.Login)
	if !ok {
		return core.Problem{Code: 400, Msg: "Проверьте логин"}
	}
	hash, err := newPass(in.Password)
	if err != nil {
		return err
	}
	actor := core.Actor{Login: login, IP: in.IP}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(319127)"); err != nil {
			return err
		}
		var required bool
		if err := tx.QueryRowContext(ctx, setupRequiredSQL).Scan(&required); err != nil {
			return err
		}
		if !required {
			return core.Problem{Code: 409, Msg: "Первичная настройка уже выполнена"}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO staff(login,pass,role,dept,enabled,directory) VALUES($1,$2,$3,$4,$5,$6)", login, hash, "Администратор", "", true, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO app_settings(key,value) VALUES('setup_completed','true') ON CONFLICT(key) DO UPDATE SET value='true'"); err != nil {
			return err
		}
		return tx.Audit(ctx, "Первичная настройка", login)
	})
}
