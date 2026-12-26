package repository_test

import (
	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodule "wa-bot/internal/modules/group"
	statusmodule "wa-bot/internal/modules/status"
)

func openTestStore(path string) (*chatrepo.MessageStore, error) {
	s, err := chatrepo.NewMessageStore(path)
	if err != nil {
		return nil, err
	}
	_ = s.SharedDB().OnInit(groupmodule.Migrate)
	_ = s.SharedDB().OnInit(statusmodule.Migrate)
	return s, nil
}
