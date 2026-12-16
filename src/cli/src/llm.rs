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

/// 领域闭集：`category` 只判领域，不再区分类型（convention/preference 等）。
const DOMAINS: &[(&str, &str)] = &[
    ("agent", "智能体自身的记忆、技能、治理、插件与运行机制"),
    ("infra", "仓库、工作副本、环境、工具链与工程操作"),
    ("writing", "写作、文档与产出物"),
    ("product", "产品形态与业务建模"),
    ("communication", "与用户的交互方式与沟通约定"),
    ("profile", "人/组织的实体档案事实"),
];

/// OpenAI 兼容的 LLM 客户端。
pub struct LlmClient {
    client: reqwest::Client,
    base_url: String,
    api_key: String,
    model: String,
}

impl LlmClient {
    /// 按仓库凭据链取配置：
    /// key: LLM_API_KEY → ~/.pi/agent/auth.json 的 deepseek.key → DEEPSEEK_API_KEY
    /// model: LLM_MODEL（缺省 deepseek-chat）
    /// base_url: LLM_BASE_URL（缺省 https://api.deepseek.com）
    pub fn new() -> Result<Self> {
        let api_key = load_api_key()?;
        let base_url = std::env::var("LLM_BASE_URL")
            .unwrap_or_else(|_| "https://api.deepseek.com".to_string());
        let model = std::env::var("LLM_MODEL").unwrap_or_else(|_| "deepseek-chat".to_string());

        Ok(Self {
            client: reqwest::Client::new(),
            base_url,
            api_key,
            model,
        })
    }

    /// 对一条记忆内容做 DIKW 分类：先判层级，再判领域。
    pub async fn classify(&self, content: &str) -> Result<Classification> {
        let layer = self.classify_layer(content).await?;
        let category = self.classify_domain(content).await?;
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

    /// 带重试的领域判定：只判领域，不动层级。
    pub async fn classify_domain_with_retry(
        &self,
        content: &str,
        max_attempts: u32,
    ) -> Result<String> {
        let mut last_err = None;
        for attempt in 1..=max_attempts {
            match self.classify_domain(content).await {
                Ok(d) => return Ok(d),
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
- knowledge：不绑定具体目标也成立的规律、关系、机制或可复用的方法（为什么会这样？）
- wisdom：绑定具体目标、价值与情境，需要在其中做取舍的行动判断（此刻应该怎么做？）

边界：「可复用的方法 / 规则 / 机制」归 knowledge；只有当条目明确是在某个目标或价值下做取舍、判断该采取什么行动时，才归 wisdom。拿不准时归 knowledge。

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

    /// 第二步：只判领域（闭集，取 DOMAINS 之一）。
    async fn classify_domain(&self, content: &str) -> Result<String> {
        let mut options = String::new();
        for (key, desc) in DOMAINS {
            options.push_str(&format!("- {}：{}\n", key, desc));
        }
        let prompt = format!(
            r#"判断以下记忆条目属于哪个领域。

只能回答一个词，从以下领域中选择：
{}
只回答领域名，不要解释。

条目内容：
{}"#,
            options, content
        );

        let response = self.chat(&prompt).await?;
        let domain = response.trim().to_lowercase();

        if !DOMAINS.iter().any(|(k, _)| *k == domain) {
            anyhow::bail!("LLM 返回了无效的领域: {}", response.trim());
        }

        Ok(domain)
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

/// 凭据链：LLM_API_KEY → ~/.pi/agent/auth.json 的 deepseek.key → DEEPSEEK_API_KEY。
fn load_api_key() -> Result<String> {
    if let Ok(k) = std::env::var("LLM_API_KEY") {
        if !k.trim().is_empty() {
            return Ok(k);
        }
    }
    if let Some(k) = key_from_auth_json() {
        return Ok(k);
    }
    if let Ok(k) = std::env::var("DEEPSEEK_API_KEY") {
        if !k.trim().is_empty() {
            return Ok(k);
        }
    }
    anyhow::bail!(
        "未找到 LLM 凭据：请设置 LLM_API_KEY，或写入 ~/.pi/agent/auth.json 的 deepseek.key，或设置 DEEPSEEK_API_KEY"
    )
}

/// 从 ~/.pi/agent/auth.json 读 deepseek.key。
fn key_from_auth_json() -> Option<String> {
    let home = std::env::var("HOME").ok()?;
    let path = std::path::Path::new(&home).join(".pi/agent/auth.json");
    let content = std::fs::read_to_string(path).ok()?;
    let value: serde_json::Value = serde_json::from_str(&content).ok()?;
    value
        .get("deepseek")?
        .get("key")?
        .as_str()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
}
