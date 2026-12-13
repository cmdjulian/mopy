package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/frontend/gateway/grpcclient"
	"github.com/moby/buildkit/util/appcontext"
	"github.com/pkg/errors"
	"gitlab.com/cmdjulian/mopy/pkg/config"
	llbUtils "gitlab.com/cmdjulian/mopy/pkg/llb"
)

var (
	filename         string
	outputLLB        bool
	outputDockerfile bool
	inspectConfig    bool
	buildkit         bool
)

func main() {
	flag.BoolVar(&outputLLB, "llb", false, "print llb to stdout")
	flag.BoolVar(&outputDockerfile, "dockerfile", false, "deprecated: Dockerfile generation was removed in mopy v2")
	flag.BoolVar(&inspectConfig, "inspect", false, "print OCI image config JSON to stdout")
	flag.BoolVar(&buildkit, "buildkit", true, "establish connection to buildkit and issue build")
	flag.StringVar(&filename, "filename", "Mopyfile.yaml", "the Mopyfile to build from")
	flag.Parse()

	if outputDockerfile {
		fmt.Fprintln(os.Stderr, "error: -dockerfile is deprecated and removed in mopy v2; mopy now generates BuildKit LLB directly (use -llb or -inspect)")
		os.Exit(1)
	}

	if outputLLB {
		if err := printLlb(filename, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	}

	if inspectConfig {
		if err := printInspect(filename, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	}

	if buildkit {
		if err := grpcclient.RunFromEnvironment(appcontext.Context(), llbUtils.Build); err != nil {
			panic(err)
		}
	}
}

func printLlb(filename string, out io.Writer) error {
	c, err := config.NewFromFilename(filename)
	if err != nil {
		return errors.Wrap(err, "opening Mopyfile")
	}

	res, err := llbUtils.BuildLLB(c, llbUtils.BuildOptions{})
	if err != nil {
		return errors.Wrap(err, "building LLB")
	}

	dt, err := res.State.Marshal(context.Background())
	if err != nil {
		return errors.Wrap(err, "marshaling llb state")
	}

	return llb.WriteTo(dt, out)
}

func printInspect(filename string, out io.Writer) error {
	c, err := config.NewFromFilename(filename)
	if err != nil {
		return errors.Wrap(err, "opening Mopyfile")
	}

	res, err := llbUtils.BuildLLB(c, llbUtils.BuildOptions{})
	if err != nil {
		return errors.Wrap(err, "building LLB")
	}

	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(res.ImageConfig)
}
