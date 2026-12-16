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
- information：经过组织、关联或处理，能回答具体问题的数据（发生了什么？）
- knowledge：不绑定具体目标也成立的规律、关系、机制或可复用的方法（为什么会这样？）
- wisdom：绑定具体目标、价值与情境，需要在其中做取舍的行动判断（此刻应该怎么做？）

边界：「可复用的方法 / 规则 / 机制」归 knowledge；只有当条目明确是在某个目标或价值下做取舍、判断该采取什么行动时，才归 wisdom。拿不准时归 knowledge。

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
    for kw in ["顾问模式", "做彻底", "外发物", "判据全在AI侧", "常用语音输入"]:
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
