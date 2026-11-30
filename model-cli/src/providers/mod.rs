pub mod anthropic;
pub mod openai;

use axum::http::StatusCode;
use bytes::Bytes;
use futures::Stream;
use std::pin::Pin;

use crate::config::ModelParams;
use crate::error::AppError;
use crate::types::{
    ChatCompletionRequest, ChatCompletionResponse, EmbeddingRequest, EmbeddingResponse,
};

/// A boxed stream of bytes (SSE chunks) or errors.
pub type ByteStream = Pin<Box<dyn Stream<Item = Result<Bytes, AppError>> + Send>>;

/// Trait that every LLM provider must implement.
#[async_trait::async_trait]
pub trait Provider: Send + Sync {
    /// Perform a non-streaming chat completion.
    async fn chat_completion(
        &self,
        request: &ChatCompletionRequest,
        params: &ModelParams,
    ) -> Result<ChatCompletionResponse, AppError>;

    /// Perform a streaming chat completion, returning an SSE byte stream.
    async fn chat_completion_stream(
        &self,
        request: &ChatCompletionRequest,
        params: &ModelParams,
    ) -> Result<ByteStream, AppError>;

    /// Perform an embedding request.
    async fn embedding(
        &self,
        request: &EmbeddingRequest,
        params: &ModelParams,
    ) -> Result<EmbeddingResponse, AppError>;
}

/// Resolve the correct provider implementation for a given provider name.
pub fn resolve_provider(provider_name: &str) -> Result<Box<dyn Provider>, AppError> {
    match provider_name {
        "openai"
        | "openai_like"
        | "together_ai"
        | "groq"
        | "deepseek"
        | "fireworks_ai"
        | "mistral"
        | "openrouter"
        | "perplexity"
        | "anyscale"
        | "deepinfra"
        | "xai"
        | "nvidia_nim"
        | "cerebras"
        | "sambanova"
        | "ollama"
        | "vllm"
        | "lm_studio"
        | "huggingface"
        | "llmman"
        | "docker_model_runner" => Ok(Box::new(openai::OpenAIProvider::new())),
        "anthropic" => Ok(Box::new(anthropic::AnthropicProvider::new())),
        "azure" | "azure_ai" => Ok(Box::new(openai::OpenAIProvider::new())),
        _ => {
            // Fall back to OpenAI-compatible for unknown providers
            tracing::warn!(
                "Unknown provider '{}', falling back to OpenAI-compatible",
                provider_name
            );
            Ok(Box::new(openai::OpenAIProvider::new()))
        }
    }
}

/// Build the complete API URL for a provider.
pub fn build_api_url(provider_name: &str, params: &ModelParams, endpoint: &str) -> String {
    if let Some(ref base) = params.api_base {
        let base = base.trim_end_matches('/');
        return format!("{}{}", base, endpoint);
    }

    match provider_name {
        "openai" => format!("https://api.openai.com/v1{}", endpoint),
        "anthropic" => format!("https://api.anthropic.com/v1{}", endpoint),
        "together_ai" => format!("https://api.together.xyz/v1{}", endpoint),
        "groq" => format!("https://api.groq.com/openai/v1{}", endpoint),
        "deepseek" => format!("https://api.deepseek.com/v1{}", endpoint),
        "fireworks_ai" => format!("https://api.fireworks.ai/inference/v1{}", endpoint),
        "mistral" => format!("https://api.mistral.ai/v1{}", endpoint),
        "openrouter" => format!("https://openrouter.ai/api/v1{}", endpoint),
        "perplexity" => format!("https://api.perplexity.ai{}", endpoint),
        "xai" => format!("https://api.x.ai/v1{}", endpoint),
        "nvidia_nim" => format!("https://integrate.api.nvidia.com/v1{}", endpoint),
        "cerebras" => format!("https://api.cerebras.ai/v1{}", endpoint),
        "sambanova" => format!("https://api.sambanova.ai/v1{}", endpoint),
        "deepinfra" => format!("https://api.deepinfra.com/v1/openai{}", endpoint),
        "ollama" => format!("http://localhost:11434/v1{}", endpoint),
        "vllm" => format!("http://localhost:8000/v1{}", endpoint),
        "lm_studio" => format!("http://localhost:1234/v1{}", endpoint),
        // llmman serves OpenAI-compatible endpoints under /v1 on its default
        // port (LLMMAN_HOST defaults to 127.0.0.1:17434).
        "llmman" => format!("http://localhost:17434/v1{}", endpoint),
        // Docker Model Runner exposes an OpenAI-compatible API at this base URL.
        // The engine path segment (engines/llama.cpp) is the default; users can
        // override via api_base if they target a different engine.
        "docker_model_runner" => {
            format!("http://localhost:12434/engines/llama.cpp/v1{}", endpoint)
        }
        "azure" | "azure_ai" => {
            // Azure requires api_base to be set; this is a compile-time fallback.
            format!(
                "https://YOUR_RESOURCE.openai.azure.com/openai/deployments/YOUR_DEPLOYMENT{}",
                endpoint
            )
        }
        _ => format!("https://api.openai.com/v1{}", endpoint),
    }
}

/// Resolve the API key, checking params first, then environment variables.
pub fn resolve_api_key(provider_name: &str, params: &ModelParams) -> Option<String> {
    if let Some(ref key) = params.api_key {
        if !key.is_empty() {
            return Some(key.clone());
        }
    }

    // Check standard environment variables
    let env_var = match provider_name {
        "openai" => "OPENAI_API_KEY",
        "anthropic" => "ANTHROPIC_API_KEY",
        "together_ai" => "TOGETHER_API_KEY",
        "groq" => "GROQ_API_KEY",
        "deepseek" => "DEEPSEEK_API_KEY",
        "fireworks_ai" => "FIREWORKS_AI_API_KEY",
        "mistral" => "MISTRAL_API_KEY",
        "openrouter" => "OPENROUTER_API_KEY",
        "perplexity" => "PERPLEXITY_API_KEY",
        "xai" => "XAI_API_KEY",
        "nvidia_nim" => "NVIDIA_API_KEY",
        "cerebras" => "CEREBRAS_API_KEY",
        "sambanova" => "SAMBANOVA_API_KEY",
        "deepinfra" => "DEEPINFRA_API_KEY",
        "azure" | "azure_ai" => "AZURE_API_KEY",
        // The key the llmman CLI presents to a daemon that requires API keys;
        // a daemon bound to loopback needs none, so an unset variable sends
        // no Authorization header.
        "llmman" => "LLMMAN_API_KEY",
        // Docker Model Runner runs locally and does not require an API key.
        // Return None so no Authorization header is sent.
        "docker_model_runner" | "ollama" | "vllm" | "lm_studio" => return None,
        _ => return None,
    };

    std::env::var(env_var).ok()
}

/// Parse upstream provider error responses into AppError.
pub fn parse_upstream_error(status: StatusCode, body: &str) -> AppError {
    if let Ok(json) = serde_json::from_str::<serde_json::Value>(body) {
        let message = json
            .get("error")
            .and_then(|e| e.get("message"))
            .and_then(|m| m.as_str())
            .unwrap_or(body);
        AppError::ProviderError {
            status,
            message: message.to_string(),
        }
    } else {
        AppError::ProviderError {
            status,
            message: body.to_string(),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn params(model: &str) -> ModelParams {
        ModelParams {
            model: model.to_string(),
            api_key: None,
            api_base: None,
            api_version: None,
            timeout: None,
            max_retries: None,
        }
    }

    #[test]
    fn llmman_is_a_known_openai_compatible_provider() {
        assert!(resolve_provider("llmman").is_ok());
    }

    #[test]
    fn llmman_defaults_to_its_local_daemon() {
        let p = params("llmman/smollm2");
        assert_eq!(
            build_api_url("llmman", &p, "/chat/completions"),
            "http://localhost:17434/v1/chat/completions"
        );
        assert_eq!(
            build_api_url("llmman", &p, "/embeddings"),
            "http://localhost:17434/v1/embeddings"
        );
    }

    #[test]
    fn llmman_api_base_overrides_the_default() {
        let mut p = params("llmman/smollm2");
        p.api_base = Some("https://llmman.example:17434/v1/".to_string());
        assert_eq!(
            build_api_url("llmman", &p, "/chat/completions"),
            "https://llmman.example:17434/v1/chat/completions"
        );
    }

    #[test]
    fn llmman_key_comes_from_params_then_llmman_api_key() {
        let mut p = params("llmman/smollm2");
        p.api_key = Some("from-config".to_string());
        assert_eq!(
            resolve_api_key("llmman", &p).as_deref(),
            Some("from-config")
        );

        // The only test that touches LLMMAN_API_KEY, so it cannot race another.
        let p = params("llmman/smollm2");
        std::env::remove_var("LLMMAN_API_KEY");
        assert_eq!(resolve_api_key("llmman", &p), None);
        std::env::set_var("LLMMAN_API_KEY", "from-env");
        assert_eq!(resolve_api_key("llmman", &p).as_deref(), Some("from-env"));
        std::env::remove_var("LLMMAN_API_KEY");
    }
}
