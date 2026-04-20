package parser

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type InstructionType string

const (
	FROM    InstructionType = "FROM"
	COPY    InstructionType = "COPY"
	RUN     InstructionType = "RUN"
	WORKDIR InstructionType = "WORKDIR"
	ENV     InstructionType = "ENV"
	CMD     InstructionType = "CMD"
)

type Instruction struct {
	Type    InstructionType
	Args    string
	LineNum int
}

func ParseFile(path string) ([]Instruction, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var insts []Instruction
	scanner := bufio.NewScanner(file)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, " ", 2)
		keyword := parts[0]
		args := ""
		if len(parts) > 1 {
			args = strings.TrimSpace(parts[1])
		}

		instType := InstructionType(keyword)
		switch instType {
		case FROM, COPY, RUN, WORKDIR, ENV, CMD:
			insts = append(insts, Instruction{
				Type:    instType,
				Args:    args,
				LineNum: lineNum,
			})
		default:
			return nil, fmt.Errorf("line %d: unrecognised instruction %q", lineNum, keyword)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return insts, nil
}

type ParsedFROM struct {
	Name string
	Tag  string
}

func ParseFROM(args string) (ParsedFROM, error) {
	parts := strings.SplitN(args, ":", 2)
	name := parts[0]
	tag := "latest"
	if len(parts) > 1 {
		tag = parts[1]
	}
	return ParsedFROM{Name: name, Tag: tag}, nil
}

type ParsedCOPY struct {
	Src  string
	Dest string
}

func ParseCOPY(args string) (ParsedCOPY, error) {
	parts := strings.Fields(args)
	if len(parts) < 2 {
		return ParsedCOPY{}, fmt.Errorf("invalid COPY args: %q", args)
	}
	dest := parts[len(parts)-1]
	src := strings.Join(parts[:len(parts)-1], " ")
	return ParsedCOPY{Src: src, Dest: dest}, nil
}

type ParsedENV struct {
	Key   string
	Value string
}

func ParseENV(args string) (ParsedENV, error) {
	parts := strings.SplitN(args, "=", 2)
	if len(parts) < 2 {
		return ParsedENV{}, fmt.Errorf("invalid ENV args (must be KEY=VALUE): %q", args)
	}
	return ParsedENV{Key: strings.TrimSpace(parts[0]), Value: strings.TrimSpace(parts[1])}, nil
}

func ParseCMD(args string) ([]string, error) {
	var cmd []string
	if err := json.Unmarshal([]byte(args), &cmd); err != nil {
		return nil, fmt.Errorf("invalid CMD args (must be JSON array): %w", err)
	}
	return cmd, nil
}
