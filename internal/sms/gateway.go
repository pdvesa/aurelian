package sms

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

type routerGateway struct {
	cfg config.GatewayConfig
	log logging.Logger
	// placeholder
}

type genericGateway struct {
	cfg config.GatewayConfig
	log logging.Logger
	// placeholder
}

// this will need config, read at startup and i guess save at creation
// for placeholder hardcode needed ones
type smsGateway interface {
	sendSMS(ctx context.Context, from, number, message string) error
}

func NewRouterGateway(c config.GatewayConfig, l logging.Logger) smsGateway {
	return &routerGateway{
		cfg: c,
		log: l,
	}
}

func (s *routerGateway) sendSMS(ctx context.Context, from, number, message string) error {
	return nil
}

func NewGenericGateway(c config.GatewayConfig, l logging.Logger) smsGateway {
	return &genericGateway{
		cfg: c,
		log: l,
	}
}

func (s *genericGateway) sendSMS(ctx context.Context, from, to, message string) error {
	s.log.Debug("Gateway hit")

	data := map[string]string{
		"To":      to,
		"From":    from,
		"Message": message,
	}

	body, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sendSMS: %w", err)
	}

	req, err := http.NewRequest("POST", s.cfg.Address, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("sendSMS: %w", err)
	}

	req.SetBasicAuth(s.cfg.User, s.cfg.Password.Reveal())
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("sendSMS: %w", err)
	}
	defer resp.Body.Close()

	//if resp.StatusCode < 200 || resp.StatusCode >= 300 {
	//	return fmt.Errorf("sendSMS: gateway returned %d", resp.StatusCode)
	//}

	return nil
}
