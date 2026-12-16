use anyhow::Result;
use serde::Serialize;
use std::fs;
use std::path::{Path, PathBuf};
use uuid::Uuid;

use crate::db::{self, Memory};
use crate::llm::LlmClient;

/// 清洗入口：遍历 raw 目录下的 .md 文件，按 § 切条，依次提炼 DIKW 后存入 SQLite。
pub async fn run(raw_dir: &str, db_path: &str, dry_run: bool) -> Result<()> {
    let raw_path = Path::new(raw_dir);
    if !raw_path.exists() {
        anyhow::bail!("原始数据目录不存在: {}", raw_dir);
    }

    let files = walkdir(raw_path)?;
    if files.is_empty() {
        anyhow::bail!("目录下没有 .md 文件: {}", raw_dir);
    }

    let conn = db::init(db_path)?;
    let llm = if dry_run {
        None
    } else {
        Some(LlmClient::new()?)
    };

    let mut total = 0;
    let mut processed = 0;
    let mut skipped = 0;
    let mut failed: Vec<FailedEntry> = Vec::new();

    for file in &files {
        let content = fs::read_to_string(file)?;
        let entries: Vec<&str> = content
            .split('§')
            .map(|s| s.trim())
            .filter(|s| !s.is_empty())
            .collect();

        println!("处理文件: {} ({} 条)", file.display(), entries.len());

        for entry_content in entries {
            total += 1;

            if dry_run {
                println!("  [dry-run] {}", truncate(entry_content, 60));
                continue;
            }

            let distillation = match llm
                .as_ref()
                .unwrap()
                .distill_with_retry(entry_content, 3)
                .await
            {
                Ok(d) => d,
                Err(e) => {
                    println!("  [提炼失败] {} ({})", truncate(entry_content, 50), e);
                    failed.push(FailedEntry {
                        content: entry_content.to_string(),
                        source_file: file.display().to_string(),
                        error: e.to_string(),
                    });
                    continue;
                }
            };

            for (layer, items) in distillation.layers() {
                for item in items {
                    let item = item.trim();
                    if item.is_empty() {
                        continue;
                    }
                    if db::exists(&conn, item)? {
                        skipped += 1;
                        continue;
                    }

                    let category = match llm
                        .as_ref()
                        .unwrap()
                        .classify_domain_with_retry(item, 3)
                        .await
                    {
                        Ok(d) => d,
                        Err(e) => {
                            println!("  [领域失败] {} ({})", truncate(item, 50), e);
                            failed.push(FailedEntry {
                                content: item.to_string(),
                                source_file: file.display().to_string(),
                                error: e.to_string(),
                            });
                            continue;
                        }
                    };

                    let memory = Memory {
                        id: Uuid::new_v4().to_string(),
                        content: item.to_string(),
                        layer: layer.to_string(),
                        category,
                        source_file: file.display().to_string(),
                        created_at: chrono::Utc::now().to_rfc3339(),
                    };

                    db::insert(&conn, &memory)?;
                    processed += 1;

                    println!(
                        "  [{}|{}] {}",
                        memory.layer,
                        memory.category,
                        truncate(&memory.content, 50)
                    );
                }
            }
        }
    }

    println!(
        "完成：原始 {} 条，新入库 {} 条，跳过 {} 条（已存在），失败 {} 条",
        total,
        processed,
        skipped,
        failed.len()
    );

    if !failed.is_empty() {
        let path = failed_path(db_path);
        write_failed(&path, &failed)?;
        println!("失败条目已写入: {}", path.display());
    }
    Ok(())
}

/// 重新分类库里已有的记忆：默认只重判领域；`with_layer` 时只重判层级。不动 raw、不新增。
pub async fn reclassify(db_path: &str, with_layer: bool) -> Result<()> {
    let conn = db::init(db_path)?;
    let llm = LlmClient::new()?;
    let items = db::all_ids_contents(&conn)?;
    if items.is_empty() {
        println!("库里没有记忆可重判: {}", db_path);
        return Ok(());
    }

    let mut updated = 0;
    let mut failed: Vec<FailedEntry> = Vec::new();

    for (id, content) in &items {
        if with_layer {
            match llm.classify_layer_with_retry(content, 3).await {
                Ok(layer) => {
                    db::update_layer(&conn, id, &layer)?;
                    updated += 1;
                    println!("  [{}] {}", layer, truncate(content, 50));
                }
                Err(e) => {
                    println!("  [失败] {} ({})", truncate(content, 50), e);
                    failed.push(FailedEntry {
                        content: content.clone(),
                        source_file: String::new(),
                        error: e.to_string(),
                    });
                }
            }
        } else {
            match llm.classify_domain_with_retry(content, 3).await {
                Ok(domain) => {
                    db::update_category(&conn, id, &domain)?;
                    updated += 1;
                    println!("  [{}] {}", domain, truncate(content, 50));
                }
                Err(e) => {
                    println!("  [失败] {} ({})", truncate(content, 50), e);
                    failed.push(FailedEntry {
                        content: content.clone(),
                        source_file: String::new(),
                        error: e.to_string(),
                    });
                }
            }
        }
    }

    println!(
        "完成：共 {} 条，重判 {} 条，失败 {} 条",
        items.len(),
        updated,
        failed.len()
    );
    if !failed.is_empty() {
        let path = failed_path(db_path);
        write_failed(&path, &failed)?;
        println!("失败条目已写入: {}", path.display());
    }
    Ok(())
}

/// 递归收集目录下的 .md 文件。
fn walkdir(dir: &Path) -> Result<Vec<PathBuf>> {
    let mut files = Vec::new();
    for entry in fs::read_dir(dir)? {
        let entry = entry?;
        let path = entry.path();
        if path.is_dir() {
            files.extend(walkdir(&path)?);
        } else if path.extension().map_or(false, |e| e == "md") {
            files.push(path);
        }
    }
    files.sort();
    Ok(files)
}

/// 截断字符串用于预览。
fn truncate(s: &str, max_chars: usize) -> String {
    let chars: Vec<char> = s.chars().collect();
    if chars.len() <= max_chars {
        s.to_string()
    } else {
        let truncated: String = chars[..max_chars].iter().collect();
        format!("{}...", truncated)
    }
}

/// 一条分类失败的记录，落盘供重试或排查。
#[derive(Serialize)]
struct FailedEntry {
    content: String,
    source_file: String,
    error: String,
}

/// 失败清单路径：与 db 同目录的 failed.jsonl。
fn failed_path(db_path: &str) -> PathBuf {
    let mut p = PathBuf::from(db_path);
    p.set_file_name("failed.jsonl");
    p
}

/// 把失败条目写成 JSON Lines。
fn write_failed(path: &Path, failed: &[FailedEntry]) -> Result<()> {
    use std::io::Write;
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)?;
    }
    let mut f = fs::File::create(path)?;
    for entry in failed {
        writeln!(f, "{}", serde_json::to_string(entry)?)?;
    }
    Ok(())
}
