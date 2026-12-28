package main

import (
	"context"
	"net/http"
	"time"

	"zwfm-metadata/utils"
)

const healthcheckTimeout = 3 * time.Second

func runHealthcheck(ctx context.Context, targetURL string) error {
	reqCtx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, http.NoBody)
	if err != nil {
		return err
	}
	return utils.DoOK(req)
}
