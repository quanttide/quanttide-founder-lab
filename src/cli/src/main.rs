mod clean;
mod db;
mod llm;

use anyhow::Result;
use clap::{Parser, Subcommand};

#[derive(Parser)]
#[command(name = "qtfounder-lab-cli")]
#[command(about = "记忆数据清洗工具：按 DIKW 模型分类并存入 SQLite")]
struct Cli {
    #[command(subcommand)]
    command: Commands,
}

#[derive(Subcommand)]
enum Commands {
    /// 清洗原始记忆文件，依次提炼 DIKW 层级后存入 SQLite
    Clean {
        /// 原始数据目录
        #[arg(long, default_value = "data/raw")]
        raw_dir: String,
        /// SQLite 数据库路径
        #[arg(long, default_value = "data/cleaned/memories.db")]
        db: String,
        /// 只预览不写库（不调用 LLM）
        #[arg(long)]
        dry_run: bool,
    },
    /// 列出记忆
    List {
        /// 按层级过滤（data/information/knowledge/wisdom）
        #[arg(long)]
        layer: Option<String>,
        /// 按领域过滤
        #[arg(long)]
        category: Option<String>,
        /// SQLite 数据库路径
        #[arg(long, default_value = "data/cleaned/memories.db")]
        db: String,
    },
    /// 显示统计信息
    Stats {
        /// SQLite 数据库路径
        #[arg(long, default_value = "data/cleaned/memories.db")]
        db: String,
    },
    /// 重新分类已有记忆：默认只重判领域，加 --layer 只重判层级；不重扫 raw
    Reclassify {
        /// 只重判层级（默认重判领域）
        #[arg(long)]
        layer: bool,
        /// SQLite 数据库路径
        #[arg(long, default_value = "data/cleaned/memories.db")]
        db: String,
    },
}

#[tokio::main]
async fn main() -> Result<()> {
    let cli = Cli::parse();
    match cli.command {
        Commands::Clean {
            raw_dir,
            db,
            dry_run,
        } => clean::run(&raw_dir, &db, dry_run).await,
        Commands::List {
            layer,
            category,
            db,
        } => db::list(&db, layer.as_deref(), category.as_deref()),
        Commands::Stats { db } => db::stats(&db),
        Commands::Reclassify { layer, db } => clean::reclassify(&db, layer).await,
    }
}
