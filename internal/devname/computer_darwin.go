package devname

import (
	"context"
	"encoding/json"
	"os/exec"
	"time"
)

func osComputerName() string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	name, _ := exec.CommandContext(ctx, "/usr/sbin/scutil", "--get", "ComputerName").Output()
	return string(name)
}

func osComputerModel() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/system_profiler", "-json", "SPHardwareDataType").Output()
	if err != nil {
		return ""
	}
	var hardware struct {
		Models []struct {
			Name string `json:"machine_name"`
		} `json:"SPHardwareDataType"`
	}
	if json.Unmarshal(out, &hardware) != nil || len(hardware.Models) == 0 {
		return ""
	}
	return hardware.Models[0].Name
}
