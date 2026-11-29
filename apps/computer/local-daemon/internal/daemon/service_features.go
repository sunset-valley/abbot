package daemon

// serviceFeatureByokEndpoint in runner.welcome's service_features says the
// Agent Service accepts path and endpoint on the BYOK summary.
const serviceFeatureByokEndpoint = "byok_endpoint"

// serviceFeatureModelGatewayUnavailable in runner.welcome's service_features
// says the Agent Service accepts the model_gateway_unavailable Run failure
// code. An older service rejects the frame, so the Daemon reports
// execution_failed to it instead.
const serviceFeatureModelGatewayUnavailable = "model_gateway_unavailable"

// serviceFeatureRuntimeFailureDetail in runner.welcome's service_features says
// the Agent Service accepts the optional detail property on
// RuntimeExecutionFailure. Older services reject unknown properties on that
// object, so the Daemon omits detail when absent.
const serviceFeatureRuntimeFailureDetail = "runtime_failure_detail"

// serviceFeatureOperationBackgroundWait in runner.welcome's service_features
// says the Agent Service accepts run.background_waiting and
// run.background_resumed Operation events.
const serviceFeatureOperationBackgroundWait = "operation_background_wait"

// serviceFeatureDynamicReasoningEfforts in runner.welcome's service_features
// says the Agent Service accepts reasoning effort tokens beyond the legacy
// seven-value set in runtime diagnostics and model source status.
const serviceFeatureDynamicReasoningEfforts = "dynamic_reasoning_efforts"
