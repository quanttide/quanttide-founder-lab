use anyhow::Result;
use serde::{Deserialize, Serialize};

/// OpenAI 兼容接口的请求体。
#[derive(Debug, Serialize, Deserialize)]
struct ChatMessage {
    role: String,
    content: String,
}

#[derive(Debug, Serialize)]
struct ChatRequest {
    model: String,
    messages: Vec<ChatMessage>,
    temperature: f32,
}

#[derive(Debug, Deserialize)]
struct ChatChoice {
    message: ChatMessage,
}

#[derive(Debug, Deserialize)]
struct ChatResponse {
    choices: Vec<ChatChoice>,
}

/// LLM 返回的分类结果。
#[derive(Debug, Deserialize)]
pub struct Classification {
    pub layer: String,
    pub category: String,
}

/// OpenAI 兼容的 LLM 客户端。
pub struct LlmClient {
    client: reqwest::Client,
    base_url: String,
    api_key: String,
    model: String,
}

impl LlmClient {
    /// 从环境变量读取配置：OPENAI_API_KEY（必填）、OPENAI_BASE_URL、OPENAI_MODEL。
    pub fn new() -> Result<Self> {
        let base_url = std::env::var("OPENAI_BASE_URL")
            .unwrap_or_else(|_| "https://api.openai.com/v1".to_string());
        let api_key = std::env::var("OPENAI_API_KEY")
            .map_err(|_| anyhow::anyhow!("请设置 OPENAI_API_KEY 环境变量"))?;
        let model = std::env::var("OPENAI_MODEL").unwrap_or_else(|_| "gpt-4o-mini".to_string());

        Ok(Self {
            client: reqwest::Client::new(),
            base_url,
            api_key,
            model,
        })
    }

    /// 对一条记忆内容做 DIKW 分类：先判层级，再判类别。
    pub async fn classify(&self, content: &str) -> Result<Classification> {
        let layer = self.classify_layer(content).await?;
        let category = self.classify_category(content).await?;
        Ok(Classification { layer, category })
    }

    /// 带重试的分类：瞬时错误（网络抖动/超时）重试，仍失败则返回最后一次错误。
    pub async fn classify_with_retry(
        &self,
        content: &str,
        max_attempts: u32,
    ) -> Result<Classification> {
        let mut last_err = None;
        for attempt in 1..=max_attempts {
            match self.classify(content).await {
                Ok(c) => return Ok(c),
                Err(e) => {
                    last_err = Some(e);
                    if attempt < max_attempts {
                        tokio::time::sleep(std::time::Duration::from_millis(500 * attempt as u64))
                            .await;
                    }
                }
            }
        }
        Err(last_err.unwrap())
    }

    /// 第一步：只判 DIKW 层级。
    async fn classify_layer(&self, content: &str) -> Result<String> {
        let prompt = format!(
            r#"根据 DIKW 模型，判断以下记忆条目属于哪一层。

只能回答一个词，从以下四个值中选：
- data：未经解释的原始事实或观察结果（记录到了什么？）
- information：经过组织、关联或处理，能回答具体问题的数据（发生了什么？）
- knowledge：从信息中归纳出的规律、关系、机制或可复用的方法（为什么会这样？）
- wisdom：结合目标、价值与情境，判断应该采取什么行动（应该怎么做？）

只回答一个词，不要解释。

条目内容：
{}"#,
            content
        );

        let response = self.chat(&prompt).await?;
        let layer = response.trim().to_lowercase();

        let valid_layers = ["data", "information", "knowledge", "wisdom"];
        if !valid_layers.contains(&layer.as_str()) {
            anyhow::bail!("LLM 返回了无效的层级: {}", response.trim());
        }

        Ok(layer)
    }

    /// 第二步：只判类别（领域/主题）。
    async fn classify_category(&self, content: &str) -> Result<String> {
        let prompt = format!(
            r#"判断以下记忆条目属于哪个领域或主题。

只能回答一个词或短语，如：agent、infra、tool-quirk、preference、convention、writing、product 等。

只回答类别名，不要解释。

条目内容：
{}"#,
            content
        );

        let response = self.chat(&prompt).await?;
        let category = response.trim().to_lowercase();

        if category.is_empty() {
            anyhow::bail!("LLM 返回了空的类别");
        }

        Ok(category)
    }

    /// 调用 OpenAI 兼容的 chat/completions 接口。
    async fn chat(&self, prompt: &str) -> Result<String> {
        let request = ChatRequest {
            model: self.model.clone(),
            messages: vec![ChatMessage {
                role: "user".to_string(),
                content: prompt.to_string(),
            }],
            temperature: 0.0,
        };

        let response = self
            .client
            .post(format!("{}/chat/completions", self.base_url))
            .header("Authorization", format!("Bearer {}", self.api_key))
            .json(&request)
            .send()
            .await?
            .error_for_status()?;

        let chat_response: ChatResponse = response.json().await?;
        let content = chat_response
            .choices
            .first()
            .ok_or_else(|| anyhow::anyhow!("LLM 返回空结果"))?
            .message
            .content
            .trim()
            .to_string();

        Ok(content)
    }
}
