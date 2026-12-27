package app_test

import (
	"os"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }
