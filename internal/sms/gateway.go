package sms

import "context"

type routerGateway struct {
	// placeholder
	// placeholder
	// placeholder
}

type ISPGateway struct {
	// placeholder
	// placeholder
	// placeholder
}

// this will need config, read at startup and i guess save at creation
// for placeholder hardcode needed ones
type smsGateway interface {
	sendSMS(ctx context.Context, number, message string) error
}

func NewRouterGateway() smsGateway {
	return &routerGateway{}
}

func NewISPGateway() smsGateway {
	return &ISPGateway{}
}

func (s *routerGateway) sendSMS(ctx context.Context, number, message string) error {
	println("HITTING GATEWAY")
	return nil
}

func (s *ISPGateway) sendSMS(ctx context.Context, number, message string) error {
	return nil
}
