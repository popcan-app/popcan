package portal

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net/http"

	"github.com/popcan-app/contracts/relay"
)

func (c *Client) RelayTicket(ctx context.Context, portal string, key ed25519.PrivateKey) (relay.TicketResponse, error) {
	if len(key) != ed25519.PrivateKeySize {
		return relay.TicketResponse{}, ErrFetch
	}
	want := relay.EndpointID(key.Public().(ed25519.PublicKey))
	o, err := origin(portal)
	if err != nil {
		return relay.TicketResponse{}, err
	}
	req, err := relay.SignRequest(key, c.Now())
	if err != nil {
		return relay.TicketResponse{}, ErrFetch
	}
	body, err := relay.EncodeTicketRequest(req)
	if err != nil {
		return relay.TicketResponse{}, ErrFetch
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, o+relay.PathTickets, bytes.NewReader(body))
	if err != nil {
		return relay.TicketResponse{}, ErrOrigin
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "application/json")
	res, err := c.do(hreq)
	if err != nil {
		return relay.TicketResponse{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return relay.TicketResponse{}, refusal(res)
	}
	raw, err := readCapped(res.Body, relay.MaxBody)
	if err != nil {
		return relay.TicketResponse{}, err
	}
	resp, err := relay.DecodeTicketResponse(raw, want)
	if err != nil {
		return relay.TicketResponse{}, ErrStatus
	}
	return resp, nil
}
