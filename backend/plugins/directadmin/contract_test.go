package directadmin

import (
	"testing"

	"github.com/tsdlamongan/whcms/backend/pkg/plugin/plugintest"
)

func TestContract(t *testing.T) { plugintest.Server(t, Plugin()) }
