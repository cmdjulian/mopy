package llb

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/containerd/platforms"
	"github.com/moby/buildkit/client/llb"
	"github.com/moby/buildkit/exporter/containerimage/exptypes"
	"github.com/moby/buildkit/frontend/dockerui"
	gatewayclient "github.com/moby/buildkit/frontend/gateway/client"
	"github.com/moby/buildkit/frontend/subrequests/outline"
	"github.com/moby/buildkit/frontend/subrequests/targets"
	ocispecs "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/pkg/errors"
	"gitlab.com/cmdjulian/mopy/pkg/config"
	"golang.org/x/sync/errgroup"
)

const (
	defaultMopyfileName = "Mopyfile.yaml"
	localNameContext    = "context"
	keyConfigPath       = "filename"
)

// Build is the main entrypoint for the mopy BuildKit gateway frontend.
// It handles BuildKit subrequests, reads the Mopyfile, builds the LLB graph
// directly via BuildLLB for each target platform, and solves it.
func Build(ctx context.Context, c gatewayclient.Client) (*gatewayclient.Result, error) {
	duc, err := dockerui.NewClient(c)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create dockerui client")
	}

	if res, handled, err := handleSubrequests(ctx, c, duc); handled || err != nil {
		return res, err
	}

	mopyConfig, err := readMopyConfig(ctx, c)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load mopy configuration")
	}

	mainCtx, err := duc.MainContext(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to load main build context")
	}

	hasUVLock := false
	if mopyConfig.PackageManager == "" && mopyConfig.ResolvedPackageManager(false) != "uv" {
		hasUVLock = hasUVLockInContext(ctx, c)
	}

	targetPlatforms := make([]*ocispecs.Platform, 0, len(duc.TargetPlatforms))
	for i := range duc.TargetPlatforms {
		p := duc.TargetPlatforms[i]
		targetPlatforms = append(targetPlatforms, &p)
	}
	if len(targetPlatforms) == 0 {
		targetPlatforms = []*ocispecs.Platform{nil}
	}

	isMultiPlatform := duc.MultiPlatformRequested || len(targetPlatforms) > 1
	exportPlatforms := &exptypes.Platforms{
		Platforms: make([]exptypes.Platform, len(targetPlatforms)),
	}
	finalResult := gatewayclient.NewResult()
	var indexAnnotations map[string]string
	var resultMu sync.Mutex

	eg, egCtx := errgroup.WithContext(ctx)
	for i, tp := range targetPlatforms {
		currentIndex := i
		currentTargetPlatform := tp

		eg.Go(func() error {
			opts := BuildOptions{
				TargetPlatform: currentTargetPlatform,
				MainContext:    mainCtx,
				BuildArgs:      duc.BuildArgs,
				ExtraLabels:    duc.Labels,
				HasUVLock:      hasUVLock,
			}

			builtImageResult, buildErr := buildImage(egCtx, c, mopyConfig, opts, duc.CacheImports, isMultiPlatform)
			if buildErr != nil {
				return errors.Wrapf(buildErr, "failed to build image for platform %v", currentTargetPlatform)
			}

			resultMu.Lock()
			builtImageResult.AddToClientResult(finalResult)
			exportPlatforms.Platforms[currentIndex] = builtImageResult.ExportPlatform
			if indexAnnotations == nil && len(builtImageResult.Annotations) > 0 {
				indexAnnotations = builtImageResult.Annotations
			}
			resultMu.Unlock()
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return nil, err
	}

	if isMultiPlatform {
		dt, err := json.Marshal(exportPlatforms)
		if err != nil {
			return nil, errors.Wrap(err, "failed to marshal multi-platform export metadata")
		}
		finalResult.AddMeta(exptypes.ExporterPlatformsKey, dt)
		for k, v := range indexAnnotations {
			finalResult.AddMeta(exptypes.AnnotationIndexKey(k), []byte(v))
		}
	}

	return finalResult, nil
}

func handleSubrequests(ctx context.Context, c gatewayclient.Client, duc *dockerui.Client) (*gatewayclient.Result, bool, error) {
	return duc.HandleSubrequest(ctx, dockerui.RequestHandler{
		Outline: func(ctx context.Context) (*outline.Outline, error) {
			cfg, err := readMopyConfig(ctx, c)
			if err != nil {
				return nil, err
			}
			secretIDs := collectConfigSecretIDs(cfg)
			secrets := make([]outline.Secret, 0, len(secretIDs))
			for _, id := range secretIDs {
				secrets = append(secrets, outline.Secret{Name: id})
			}
			return &outline.Outline{
				Name:        "default",
				Description: fmt.Sprintf("Python %s (%s/%s)", cfg.PythonVersion, cfg.Flavour, cfg.ResolvedPackageManager(false)),
				Secrets:     secrets,
			}, nil
		},
		ListTargets: func(ctx context.Context) (*targets.List, error) {
			cfg, err := readMopyConfig(ctx, c)
			if err != nil {
				return nil, err
			}
			return &targets.List{
				Targets: []targets.Target{
					{
						Name:        "default",
						Default:     true,
						Description: fmt.Sprintf("Python %s (%s/%s)", cfg.PythonVersion, cfg.Flavour, cfg.ResolvedPackageManager(false)),
					},
				},
			}, nil
		},
	})
}

// buildResult holds information about a single platform's build result.
type buildResult struct {
	Reference      gatewayclient.Reference
	ImageConfig    []byte
	Annotations    map[string]string
	Platform       *ocispecs.Platform
	MultiPlatform  bool
	ExportPlatform exptypes.Platform
}

// AddToClientResult merges a single platform's build result into the final gateway client result.
func (br *buildResult) AddToClientResult(cr *gatewayclient.Result) {
	if br.MultiPlatform {
		cr.AddMeta(fmt.Sprintf("%s/%s", exptypes.ExporterImageConfigKey, br.ExportPlatform.ID), br.ImageConfig)
		cr.AddRef(br.ExportPlatform.ID, br.Reference)
		p := br.ExportPlatform.Platform
		for k, v := range br.Annotations {
			cr.AddMeta(exptypes.AnnotationManifestKey(&p, k), []byte(v))
		}
	} else {
		cr.AddMeta(exptypes.ExporterImageConfigKey, br.ImageConfig)
		cr.SetRef(br.Reference)
		for k, v := range br.Annotations {
			cr.AddMeta(exptypes.AnnotationManifestKey(nil, k), []byte(v))
		}
	}
}

// buildImage constructs the LLB state via BuildLLB and solves it for a specific platform.
func buildImage(
	ctx context.Context,
	c gatewayclient.Client,
	cfg *config.Config,
	opts BuildOptions,
	cacheImports []gatewayclient.CacheOptionsEntry,
	isMultiPlatformBuild bool,
) (*buildResult, error) {
	result := buildResult{
		Platform:      opts.TargetPlatform,
		MultiPlatform: isMultiPlatformBuild,
	}

	out, err := BuildLLB(cfg, opts)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build LLB state")
	}

	result.Annotations = out.Annotations
	result.ImageConfig, err = json.Marshal(out.ImageConfig)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal image config to JSON")
	}

	def, err := out.State.Marshal(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal LLB state to definition")
	}

	solveRequest := gatewayclient.SolveRequest{
		Definition:   def.ToPB(),
		CacheImports: cacheImports,
	}
	res, err := c.Solve(ctx, solveRequest)
	if err != nil {
		return nil, errors.Wrap(err, "failed to solve LLB definition")
	}

	result.Reference, err = res.SingleRef()
	if err != nil {
		return nil, errors.Wrap(err, "failed to get single reference from solve result")
	}

	result.ExportPlatform = exptypes.Platform{Platform: platforms.DefaultSpec()}
	if result.Platform != nil {
		result.ExportPlatform.Platform = *result.Platform
	}
	result.ExportPlatform.ID = platforms.Format(result.ExportPlatform.Platform)

	return &result, nil
}

// readMopyConfig loads the Mopyfile from the main build context.
func readMopyConfig(ctx context.Context, c gatewayclient.Client) (*config.Config, error) {
	opts := c.BuildOpts().Opts
	filename := opts[keyConfigPath]
	if filename == "" {
		filename = defaultMopyfileName
	}

	internalName := "load mopy definition"
	if filename != defaultMopyfileName {
		internalName += " from " + filename
	}

	src := llb.Local(
		localNameContext,
		llb.IncludePatterns([]string{filename}),
		llb.SessionID(c.BuildOpts().SessionID),
		llb.SharedKeyHint(defaultMopyfileName),
		dockerui.WithInternalName(internalName),
	)

	def, err := src.Marshal(ctx)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to marshal local source for Mopyfile (%s)", filename)
	}

	res, err := c.Solve(ctx, gatewayclient.SolveRequest{Definition: def.ToPB()})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to solve for Mopyfile source (%s)", filename)
	}

	ref, err := res.SingleRef()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get single reference for Mopyfile source solve (%s)", filename)
	}

	mopyfileYaml, err := ref.ReadFile(ctx, gatewayclient.ReadRequest{Filename: filename})
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read Mopyfile content: %s", filename)
	}

	cfg, err := config.NewFromBytes(mopyfileYaml)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse Mopyfile YAML content")
	}

	return cfg, nil
}

func hasUVLockInContext(ctx context.Context, c gatewayclient.Client) bool {
	src := llb.Local(
		localNameContext,
		llb.IncludePatterns([]string{"uv.lock"}),
		llb.SessionID(c.BuildOpts().SessionID),
		llb.SharedKeyHint("uv.lock"),
		dockerui.WithInternalName("check uv.lock in context"),
	)

	def, err := src.Marshal(ctx)
	if err != nil {
		return false
	}

	res, err := c.Solve(ctx, gatewayclient.SolveRequest{Definition: def.ToPB()})
	if err != nil {
		return false
	}

	ref, err := res.SingleRef()
	if err != nil {
		return false
	}

	_, err = ref.StatFile(ctx, gatewayclient.StatRequest{Path: "uv.lock"})
	return err == nil
}
