package network

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// PacketLimitsFileName is the packet limits' file in the server folder, as BDS names it.
const PacketLimitsFileName = "packetlimitconfig.json"

// bucketAlgorithm is the one way of counting the file knows: a bucket that packets fill and time
// drains.
const bucketAlgorithm = "BucketPacketLimitAlgorithm"

// limitFile is the file as BDS writes it.
type limitFile struct {
	// LimitGroups are the limits.
	LimitGroups []limitFileGroup `json:"limitGroups"`
}

// limitFileGroup is kinds of packets that share a limit.
type limitFileGroup struct {
	// PacketIDs are the packets, by ID.
	PacketIDs []uint32 `json:"minecraftPacketIds"`
	// Algorithm is how they are counted.
	Algorithm struct {
		// Name is bucketAlgorithm.
		Name string `json:"name"`
		// Params is the bucket.
		Params struct {
			// DrainRate is how many packets drain from the bucket each second.
			DrainRate float32 `json:"drainRatePerSec"`
			// Size is how many packets fill the bucket.
			Size float32 `json:"maxBucketSize"`
		} `json:"params"`
	} `json:"algorithm"`
}

// readLimitGroups reads the groups of a packet limits' file. The login's packets may be among them:
// they come before the limits apply.
func readLimitGroups(path string) ([]PacketGroup, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the server's own setting
	if err != nil {
		return nil, err
	}
	var f limitFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	groups := make([]PacketGroup, 0, len(f.LimitGroups))
	for i, g := range f.LimitGroups {
		p := g.Algorithm.Params
		switch {
		case g.Algorithm.Name != bucketAlgorithm:
			return nil, fmt.Errorf("read %s: group %d: unknown algorithm %q, only %s is known", path, i+1, g.Algorithm.Name, bucketAlgorithm)
		case p.Size < 1 || p.DrainRate <= 0:
			return nil, fmt.Errorf("read %s: group %d: maxBucketSize must be at least 1 and drainRatePerSec above 0", path, i+1)
		}
		groups = append(groups, PacketGroup{IDs: g.PacketIDs, Limit: PacketLimit{Burst: p.Size, PerSecond: p.DrainRate}})
	}
	return groups, nil
}

// LoadPacketLimits has the groups of a file in BDS's form (PacketLimitsFileName) limit packets in
// place of Config.PacketLimits' own, for the players online too. Without the file the own groups
// hold; on another error nothing changes. With LimitOff it does nothing. Runs: anywhere.
func (l *Listener) LoadPacketLimits(path string) error {
	conf := l.conf.PacketLimits
	switch groups, err := readLimitGroups(path); {
	case err == nil:
		conf.Groups = groups
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	l.limits.Store(newLimitTable(conf))
	return nil
}
