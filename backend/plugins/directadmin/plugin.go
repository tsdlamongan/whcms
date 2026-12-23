package directadmin

import "github.com/tsdlamongan/whcms/backend/pkg/plugin"

// Plugin describes DirectAdmin to the core.
func Plugin() plugin.ServerPlugin {
	return plugin.ServerPlugin{
		ID:   providerName,
		Name: "DirectAdmin",
		About: plugin.About{
			Description: "Creates and manages hosting accounts on a DirectAdmin server.",
			Author:      "WHCMS", URL: "https://docs.directadmin.com",
		},
		Port:      2222,
		ClientURL: func(hostname string) string { return "https://" + hostname + ":2222" },
		New: func(h plugin.Host) plugin.ServerModule {
			return New(Config{TLSInsecureSkipVerify: h.SkipTLSVerify}, nil, h.Log, h.Clock)
		},
	}
}
