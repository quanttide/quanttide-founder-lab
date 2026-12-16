use anyhow::Result;
use rusqlite::{params, Connection};
use serde::{Deserialize, Serialize};

/// 一条记忆，对应记忆规格的四个字段，外加溯源信息。
#[derive(Debug, Serialize, Deserialize)]
pub struct Memory {
    pub id: String,
    pub content: String,
    pub layer: String,
    pub category: String,
    pub source_file: String,
    pub created_at: String,
}

/// 建库并初始化表结构。
pub fn init(db_path: &str) -> Result<Connection> {
    if let Some(parent) = std::path::Path::new(db_path).parent() {
        std::fs::create_dir_all(parent)?;
    }
    let conn = Connection::open(db_path)?;
    conn.execute(
        "CREATE TABLE IF NOT EXISTS memories (
            id TEXT PRIMARY KEY,
            content TEXT NOT NULL,
            layer TEXT NOT NULL CHECK (layer IN ('data', 'information', 'knowledge', 'wisdom')),
            category TEXT NOT NULL,
            source_file TEXT NOT NULL,
            created_at TEXT NOT NULL
        )",
        [],
    )?;
    conn.execute(
        "CREATE INDEX IF NOT EXISTS idx_memories_layer ON memories(layer)",
        [],
    )?;
    conn.execute(
        "CREATE INDEX IF NOT EXISTS idx_memories_category ON memories(category)",
        [],
    )?;
    Ok(conn)
}

/// 插入一条记忆（同 id 覆盖）。
pub fn insert(conn: &Connection, memory: &Memory) -> Result<()> {
    conn.execute(
        "INSERT OR REPLACE INTO memories (id, content, layer, category, source_file, created_at)
         VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
        params![
            memory.id,
            memory.content,
            memory.layer,
            memory.category,
            memory.source_file,
            memory.created_at
        ],
    )?;
    Ok(())
}

/// 按内容查重，已存在则返回 true。
pub fn exists(conn: &Connection, content: &str) -> Result<bool> {
    let count: i64 = conn.query_row(
        "SELECT COUNT(*) FROM memories WHERE content = ?1",
        [content],
        |row| row.get(0),
    )?;
    Ok(count > 0)
}

/// 读出所有记忆的 id 与内容，供重新分类。
pub fn all_ids_contents(conn: &Connection) -> Result<Vec<(String, String)>> {
    let mut stmt = conn.prepare("SELECT id, content FROM memories")?;
    let rows = stmt.query_map([], |row| {
        Ok((row.get::<_, String>(0)?, row.get::<_, String>(1)?))
    })?;
    let mut out = Vec::new();
    for row in rows {
        out.push(row?);
    }
    Ok(out)
}

/// 更新一条记忆的领域（category）。
pub fn update_category(conn: &Connection, id: &str, category: &str) -> Result<()> {
    conn.execute(
        "UPDATE memories SET category = ?1 WHERE id = ?2",
        params![category, id],
    )?;
    Ok(())
}

/// 更新一条记忆的层级（layer）。
pub fn update_layer(conn: &Connection, id: &str, layer: &str) -> Result<()> {
    conn.execute(
        "UPDATE memories SET layer = ?1 WHERE id = ?2",
        params![layer, id],
    )?;
    Ok(())
}

/// 列出记忆，可按层级与类别过滤。
pub fn list(db_path: &str, layer: Option<&str>, category: Option<&str>) -> Result<()> {
    let conn = Connection::open(db_path)?;
    let mut stmt = conn.prepare(
        "SELECT id, content, layer, category, source_file, created_at
         FROM memories
         WHERE (?1 IS NULL OR layer = ?2)
           AND (?3 IS NULL OR category = ?4)
         ORDER BY created_at",
    )?;
    let rows = stmt.query_map(params![layer, layer, category, category], |row| {
        Ok(Memory {
            id: row.get(0)?,
            content: row.get(1)?,
            layer: row.get(2)?,
            category: row.get(3)?,
            source_file: row.get(4)?,
            created_at: row.get(5)?,
        })
    })?;

    let mut count = 0;
    for row in rows {
        let m = row?;
        println!("[{}] {} ({})", m.layer, m.content, m.category);
        count += 1;
    }
    println!("共 {} 条", count);
    Ok(())
}

/// 按层级与类别统计。
pub fn stats(db_path: &str) -> Result<()> {
    let conn = Connection::open(db_path)?;

    println!("层级统计：");
    let mut stmt =
        conn.prepare("SELECT layer, COUNT(*) FROM memories GROUP BY layer ORDER BY layer")?;
    let rows = stmt.query_map([], |row| {
        Ok((row.get::<_, String>(0)?, row.get::<_, i64>(1)?))
    })?;
    for row in rows {
        let (layer, count) = row?;
        println!("  {}: {}", layer, count);
    }

    println!("类别统计：");
    let mut stmt = conn.prepare(
        "SELECT category, COUNT(*) FROM memories GROUP BY category ORDER BY COUNT(*) DESC",
    )?;
    let rows = stmt.query_map([], |row| {
        Ok((row.get::<_, String>(0)?, row.get::<_, i64>(1)?))
    })?;
    for row in rows {
        let (category, count) = row?;
        println!("  {}: {}", category, count);
    }

    let total: i64 = conn.query_row("SELECT COUNT(*) FROM memories", [], |row| row.get(0))?;
    println!("总计: {}", total);
    Ok(())
}
