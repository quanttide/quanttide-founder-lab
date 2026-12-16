#!/usr/bin/env python3
"""一次性实验：测 knowledge/wisdom 判定在重复调用下是否稳定。"""
import json
import os
import sqlite3
import urllib.request
from collections import Counter

DB = os.path.join(os.path.dirname(__file__), "..", "data", "cleaned", "memories.db")

PROMPT = """根据 DIKW 模型，判断以下记忆条目属于哪一层。

只能回答一个词，从以下四个值中选：
- data：未经解释的原始事实或观察结果（记录到了什么？）
- information：经过组织、获得语境的事实，能回答具体问题（发生了什么？）
- knowledge：可解释、可复用的规律、关系、机制和方法，回答「怎么」「为什么有效」。
- wisdom：结合目标、约束、价值与情境作出判断，回答「为什么」「该不该」「应该怎么做」。

knowledge 与 wisdom 的边界：
- knowledge：可复用的规律、关系、机制、方法和操作规则，回答「怎么做」或「为什么有效」。即使采用祈使句、规范句或约定句，只要主要描述的是可复用的方法，就归入 knowledge。
- wisdom：结合目标、约束、价值、风险或具体情境作出的判断、取舍和行动原则，回答「该不该做」「什么时候做」「应该如何选择」。包括对用户意图、授权边界、自主程度、风险和沟通方式的情境化判断。

判断优先级：
1. 如果内容的核心是情境化判断、行动取舍或行为决策，归 wisdom。
2. 如果内容的核心是可复用的方法、规律或操作机制，归 knowledge。
3. 不得仅因为内容采用祈使句、规则句或规范句，就将其归入 knowledge。
4. 不得仅因为内容包含「应该」「必须」等措辞，就将其归入 wisdom。
5. 判断依据是内容实际表达的认知性质，而不是句式或表面形式。

只回答一个词，不要解释。

条目内容：
{content}"""


def chat(content):
    body = json.dumps({
        "model": os.environ.get("LLM_MODEL", "deepseek-chat"),
        "messages": [{"role": "user", "content": PROMPT.format(content=content)}],
        "temperature": 0.0,
    }).encode()
    req = urllib.request.Request(
        os.environ.get("LLM_BASE_URL", "https://api.deepseek.com") + "/chat/completions",
        data=body,
        headers={
            "Authorization": "Bearer " + os.environ["DEEPSEEK_API_KEY"],
            "Content-Type": "application/json",
        },
    )
    with urllib.request.urlopen(req, timeout=60) as r:
        data = json.load(r)
    return data["choices"][0]["message"]["content"].strip().lower()


def main():
    conn = sqlite3.connect(DB)
    rows = [r[0] for r in conn.execute("SELECT content FROM memories")]
    picks = []
    for kw in ["顾问模式", "做彻底", "外发物", "判据全在AI侧", "常用语音输入", "中文交流", "长作业", "STT"]:
        for c in rows:
            if kw in c:
                picks.append((kw, c))
                break

    for kw, content in picks:
        results = [chat(content) for _ in range(5)]
        dist = Counter(results)
        print(f"[{kw}] {dict(dist)}")
        print("   ", content[:60].replace("\n", " "))


if __name__ == "__main__":
    main()
