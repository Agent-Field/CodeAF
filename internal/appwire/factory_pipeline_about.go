package appwire

// FeatureFactoryPipelineAbout is announced in hello when every pipeline
// choice (factory.library's pipelines and factory.pipeline's
// pipeline.pipelines) carries about, the one line its own layer says it is
// for: a repository file's or the library's `about:` key, a map of pipeline
// name to one line of at most 160 bytes. Absent when that layer says none.
const FeatureFactoryPipelineAbout = "factory.pipeline_about"

func withFactoryPipelineAboutFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeatureFactoryPipelineAbout)
	}
	return hello
}
