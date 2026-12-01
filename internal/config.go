package internal

import (
	"os"

	"github.com/Cadeusept/dependency-validator/internal/entities"
	"go.yaml.in/yaml/v3"
)

type Config struct {
	Repos []entities.Repo `yaml:"repos"`
}

func LoadConfig(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}

	data = []byte(os.ExpandEnv(string(data)))

	err = yaml.Unmarshal(data, &cfg)
	return cfg, err
}
