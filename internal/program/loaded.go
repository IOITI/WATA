package program

import (
	"log/slog"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
)

// LoadConfig reads a configuration for a command, and says of it what Python's ConfigurationManager does: why it is
// refused, or what is worth a warning and that it passed.
func LoadConfig(path string, log *slog.Logger) (*config.Config, error) {
	said := logging.Named(log, "src.configuration")
	c, err := config.Load(path)
	if err != nil {
		said.Error(err.Error())
		return nil, err
	}
	for _, warning := range c.Warnings {
		said.Warn(warning)
	}
	said.Info("Configuration validation successful")
	return c, nil
}
