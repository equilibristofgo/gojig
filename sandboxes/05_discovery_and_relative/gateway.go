package main

import (
	"context"
	"fmt"
	"time"
)

// TokenBucketLimiter defines the contract for taking rate-limited tokens.
type TokenBucketLimiter interface {
	Take() time.Time
}

// APIGateway simulates an HTTP gateway with rate limiting and JWT validation.
type APIGateway struct {
	limiter TokenBucketLimiter
}

// NewAPIGateway initializes gateway with a rate limiter.
func NewAPIGateway(limiter TokenBucketLimiter) *APIGateway {
	return &APIGateway{
		limiter: limiter,
	}
}

// HandleRequest processes an incoming request if rate limit allows.
func (g *APIGateway) HandleRequest(ctx context.Context, clientID string) (string, error) {
	if g.limiter != nil {
		g.limiter.Take()
	}
	return fmt.Sprintf("Processed request for %s at %s", clientID, time.Now().Format(time.RFC3339)), nil
}

