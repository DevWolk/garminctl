package connect

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/DevWolk/garminctl/internal/ship/hostfile"
)

type ledger map[string]string // watch path -> "size|modified"

func (c *Cloud) ledgerPath(unitID uint64) string {
	return filepath.Join(c.cacheDir, fmt.Sprintf("uploaded-%d.json", unitID))
}

func (c *Cloud) loadLedger(unitID uint64) (ledger, error) {
	err := hostfile.ProtectDir(c.cacheDir)
	if err == nil {
		err = hostfile.ProtectFile(c.ledgerPath(unitID))
	}

	if errors.Is(err, os.ErrNotExist) {
		return ledger{}, nil
	}

	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(c.ledgerPath(unitID))
	if err != nil {
		return nil, err
	}

	var l ledger
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}

	if l == nil {
		return nil, errors.New("upload ledger must be a JSON object")
	}

	return l, nil
}

func (c *Cloud) saveLedger(unitID uint64, l ledger) error {
	data, err := json.MarshalIndent(l, "", " ")
	if err != nil {
		return err
	}

	return hostfile.WriteFile(c.ledgerPath(unitID), data)
}
