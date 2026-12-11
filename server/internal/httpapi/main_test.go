package httpapi

import (
	"os"
	"testing"

	"github.com/hackerank/dopamine-chess/server/internal/engine/enginetest"
)

func TestMain(m *testing.M) {
	// Game tests start fake UCI engines as child copies of this test binary;
	// in such a child, become the engine instead of running tests.
	enginetest.RunIfFake()
	os.Exit(m.Run())
}
