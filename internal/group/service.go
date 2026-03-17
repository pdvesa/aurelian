package group

import "context"

type service interface {
	createGroup(ctx context.Context) error
	listGroup(ctx context.Context) error
	findGroup(ctx context.Context) error
	deleteGroup(ctx context.Context) error
	updateGroup(ctx context.Context) error
}

type srv struct{} // i love go naming convs

func NewService() service {
	return &srv{}
}

func (s *srv) createGroup(ctx context.Context) error {
	return nil
}

func (s *srv) listGroup(ctx context.Context) error {
	return nil
}

func (s *srv) findGroup(ctx context.Context) error {
	return nil
}

func (s *srv) deleteGroup(ctx context.Context) error {
	return nil
}

func (s *srv) updateGroup(ctx context.Context) error {
	return nil
}
