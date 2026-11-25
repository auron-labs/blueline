package cli

// cli_config.go: defaults for flags from the environment and a config file.

import (
	"blueline/internal/appdata"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// envPrefix starts the name of every variable that sets a flag.
const envPrefix = "BLUELINE"

// unconfigurable are the flags that never take a default.
var unconfigurable = map[string]bool{"help": true, "version": true, "config": true}

// applyConfig gives each flag of cmd that was not set on the command line the
// value from the environment or the config file. A flag is named by its command
// path and name: `serve --port` is BLUELINE_SERVE_PORT, or `port` under `serve`
// in the file. Precedence is the command line, then the environment, then the
// file, then the flag's own default.
func applyConfig(cmd *cobra.Command, file string) error {
	v := viper.New()
	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()
	if file != "" {
		v.SetConfigFile(file)
	} else {
		dir, err := appdata.Dir()
		if err != nil {
			return err
		}
		v.SetConfigName("config")
		v.AddConfigPath(dir)
	}
	if err := v.ReadInConfig(); err != nil {
		// Only the default location may be missing.
		if _, missing := errors.AsType[viper.ConfigFileNotFoundError](err); file != "" || !missing {
			return fmt.Errorf("read file: %w", err)
		}
	}

	prefix := strings.Join(strings.Fields(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name())), ".")
	if prefix != "" {
		prefix += "."
	}
	var err error
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		key := prefix + f.Name
		if err != nil || f.Changed || unconfigurable[f.Name] || !v.IsSet(key) {
			return
		}
		// Value.Set, unlike Flags().Set, leaves Changed false, so a default from
		// the file does not count as the flag being given.
		if sv, ok := f.Value.(pflag.SliceValue); ok {
			err = sv.Replace(v.GetStringSlice(key))
		} else {
			err = f.Value.Set(v.GetString(key))
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", key, err)
		}
	})
	return err
}
