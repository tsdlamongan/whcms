package duitku

import (
	"context"

	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
)

// Plugin describes the Duitku gateway to the core.
func Plugin() plugin.GatewayPlugin {
	return plugin.GatewayPlugin{
		ID:   "duitku",
		Name: "Duitku",
		About: plugin.About{
			Description: "Virtual accounts, QRIS, e-wallets, cards and retail outlets through Duitku.",
			Author:      "WHCMS", URL: "https://docs.duitku.com",
		},
		Fields: []plugin.Field{
			{Key: "merchant_code", Label: "Merchant Code", Help: "Your Duitku merchant code.", Required: true, Env: "DUITKU_MERCHANT_CODE"},
			{Key: "mode", Label: "Mode", Required: true, Default: "sandbox", Env: "DUITKU_ENV", Options: []plugin.Option{
				{Value: "sandbox", Label: "Sandbox"}, {Value: "production", Label: "Production"},
			}},
			{Key: "base_url", Label: "Base URL", Env: "DUITKU_BASE_URL",
				Help: "Only for a custom endpoint, such as the local mock server. Leave blank to use the URL of the selected mode."},
			{Key: "api_key", Label: "API Key", Required: true, Secret: true, Env: "DUITKU_API_KEY",
				Help: "Stored encrypted. While it is blank, the DUITKU_API_KEY environment variable is used."},
		},
		New: func(h plugin.Host) plugin.PaymentGateway {
			return New(Config{CallbackURL: h.CallbackURL}, func(ctx context.Context) (Credentials, error) {
				v, err := h.Config(ctx)
				if err != nil {
					return Credentials{}, err
				}
				return Credentials{MerchantCode: v["merchant_code"], APIKey: v["api_key"], BaseURL: baseURL(v)}, nil
			}, nil, h.Log, h.Clock)
		},
	}
}

func baseURL(v plugin.Values) string {
	if v["base_url"] != "" {
		return v["base_url"]
	}
	if v["mode"] == "production" {
		return "https://passport.duitku.com"
	}
	return "https://sandbox.duitku.com"
}
