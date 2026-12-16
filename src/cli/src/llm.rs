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

    /// 带重试的层级判定：只判层级，不动领域。
    pub async fn classify_layer_with_retry(
        &self,
        content: &str,
        max_attempts: u32,
    ) -> Result<String> {
        let mut last_err = None;
        for attempt in 1..=max_attempts {
            match self.classify_layer(content).await {
                Ok(l) => return Ok(l),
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
- data：尚未建立语义关系的原始记录或独立字段值（如姓名、标识、数值），记录到了什么？
- information：经过组织、建立语义关系的事实，回答「是什么」「在哪里」「当前是什么状态」。
- knowledge：从事实中提炼出的规律、关系、机制和可复用方法，回答「为什么」「怎么运作」「怎么做」。
- wisdom：结合目标、约束、价值、风险与情境作出的判断，回答「为什么」「该不该」「应该怎么做」。

判断顺序：
1. 它是在陈述一个事实、位置、状态或配置吗？是 → information。
2. 它是在描述事实之间的规律、机制或可复用方法吗？是 → knowledge。
3. 它是在依据目标、价值、风险或情境作判断吗？是 → wisdom。

DIKW 是认知层级，不是信息重要性或记忆粒度的分类：一条记忆即使非常重要、长期稳定、每次会话都需要，也不意味着它属于 data；层级取决于它表达的认知内容。

注意 information 不等于所有具体事实：
- 「某文件位于某目录」是 information。
- 「某文件按行编号注入提示词」描述运行机制，是 knowledge。
- 「预算不足时优先保留经过实际纠错验证的规则」是 wisdom。

information 与 knowledge 的边界不要退化成「具体内容 vs 抽象内容」：抽象事实仍可能是 information，具体的技术机制也仍是 knowledge。

knowledge 与 wisdom 的边界：
- knowledge：可复用的规律、关系、机制、方法和操作规则，回答「怎么做」或「为什么有效」。即使采用祈使句、规范句或约定句，只要主要描述的是可复用的方法，就归入 knowledge。
- wisdom：结合目标、约束、价值、风险或具体情境作出的判断、取舍和行动原则，回答「该不该做」「什么时候做」「应该如何选择」。包括对用户意图、授权边界、自主程度、风险和沟通方式的情境化判断。

用户约定与 wisdom 的区分：
用户明确指定的偏好、约定、路径、配置和操作流程，不因其具有权威性或约束力就自动归入 wisdom。
- 描述确定事实、既定约定、操作步骤的，归入 knowledge。
- 描述判断标准、价值取舍、授权边界、风险控制和情境化决策的，归入 wisdom。
- 用户明确作出的选择，如果只记录选择结果，属于 knowledge；如果记录选择背后的判断依据和取舍原则，属于 wisdom。

判断优先级：
1. 如果内容的核心是情境化判断、行动取舍或行为决策，归 wisdom。
2. 如果内容的核心是可复用的方法、规律或操作机制，归 knowledge。
3. 不得仅因为内容采用祈使句、规则句或规范句，就将其归入 knowledge。
4. 不得仅因为内容包含「应该」「必须」等措辞，就将其归入 wisdom。
5. 判断依据是内容实际表达的认知性质，而不是句式或表面形式。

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
