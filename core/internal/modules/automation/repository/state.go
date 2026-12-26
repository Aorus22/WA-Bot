package repository

import "wa-bot/internal/modules/automation/model"

type UserStateRepository interface {
	AddUser(jid, status string, cancel func())
	ClearUser(jid string)
	GetUserStatus(jid string) (*model.UserState, error)
	CancelUser(jid string) error
	UpdateProcessContext(jid string, cancel func())
	SetUserState(jid, state string)
	ClearUserState(jid string)
	GetUserState(jid string) (string, error)
	GetUserStateSimple(jid string) string
	CancelUserState(jid string) error
}
