#!/usr/bin/env python3
"""Build the read-only ARTEX POC knowledge pack from a red-team documentation tree.

Only Markdown documents are imported. Scripts, payloads, archives and other
executable artifacts are deliberately ignored: the pack is reference material
for people and agents, never an execution pipeline.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from collections import Counter
from datetime import date
from pathlib import Path

MAX_DOC_BYTES = 200_000
MAX_CONTENT_CHARS = 120_000
MAX_SUMMARY_CHARS = 280
MAX_TITLE_CHARS = 200
FORMAT = "artex-poc-pack-v1"

EMAIL_RE = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+")
JWT_RE = re.compile(r"eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{5,}")
PRIVATE_KEY_RE = re.compile(
    r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----",
    re.S,
)
KNOWN_TOKEN_RE = re.compile(
    r"\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|"
    r"sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|xox[baprs]-[A-Za-z0-9-]{10,})\b"
)
BEARER_RE = re.compile(r"(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{16,}")
SECRET_ASSIGN_RE = re.compile(
    r"(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|"
    r"password|passwd|secret)\b(\s*[:=]\s*[\"']?)([A-Za-z0-9_\-]{24,})([\"']?)"
)
CVE_RE = re.compile(r"\bCVE-\d{4}-\d{4,}\b", re.I)
HEADING_RE = re.compile(r"^\s{0,3}#{1,3}\s+(.+?)\s*#*\s*$")
FENCE_RE = re.compile(r"^\s*```")
GENERIC_TITLES = {
    "poc",
    "poc.md",
    "漏洞",
    "说明",
    "readme",
    "漏洞复现",
    "复现",
}

CATEGORY_RULES = [
    ("rce", ("rce", "远程代码执行", "命令执行", "代码执行", "反序列化", "getshell", "webshell", "文件上传", "任意文件写", "模板注入")),
    ("sqli", ("sqli", "sql 注入", "sql注入", "sql injection", "注入点")),
    ("ssrf", ("ssrf", "服务端请求伪造", "服务端请求")),
    ("access-control", ("未授权", "越权", "idor", "权限绕过", "鉴权绕过", "认证绕过", "免登录", "auth bypass", "unauth", "访问控制", "弱口令", "默认口令")),
    ("file-access", ("任意文件读", "文件读取", "文件包含", "lfi", "路径穿越", "目录穿越", "任意文件下载")),
    ("xss", ("xss", "跨站脚本", "csrf", "postmessage", "跨站请求")),
    ("disclosure", ("信息泄露", "泄露", "敏感信息", "源码", "配置读取", "密钥", "token 泄露", "source leak", "disclosure")),
    ("infra", ("云", "kubernetes", "k8s", "docker", "容器", "nginx", "gateway", "网关", "中间件", "数据库")),
]
TAG_KEYWORDS = [
    "1panel", "phpwind", "thinkphp", "webman", "fastadmin", "eyoucms", "new-api",
    "sub2api", "minio", "cloudflare", "nginx", "flask", "grpc", "jwt", "oauth",
    "ssrf", "sqli", "xss", "rce", "lfi", "idor", "webshell", "docker", "kubernetes",
    "云", "网关", "弱口令", "未授权", "越权", "认证绕过", "信息泄露", "反序列化",
]


def sanitize(text: str) -> str:
    text = text.replace("\x00", "").replace("\r\n", "\n").replace("\r", "\n")
    text = PRIVATE_KEY_RE.sub("[redacted-private-key]", text)
    text = EMAIL_RE.sub("[redacted-email]", text)
    text = JWT_RE.sub("[redacted-jwt]", text)
    text = KNOWN_TOKEN_RE.sub("[redacted-token]", text)
    text = BEARER_RE.sub("Bearer [redacted]", text)

    def redact_assignment(match: re.Match[str]) -> str:
        value = match.group(3)
        # Keep examples such as sk-xxxx / change-me while removing values that
        # look like live credentials (long, mixed and not obvious placeholders).
        if not any(ch.isdigit() for ch in value) or not any(ch.isalpha() for ch in value):
            return match.group(0)
        if value.lower() in {"x" * len(value), "0" * len(value)}:
            return match.group(0)
        return f"{match.group(1)}{match.group(2)}[redacted-secret]{match.group(4)}"

    text = SECRET_ASSIGN_RE.sub(redact_assignment, text)
    return text


def normalize_for_hash(text: str) -> str:
    text = text.replace("\r\n", "\n").replace("\r", "\n")
    text = "\n".join(line.rstrip() for line in text.split("\n"))
    return re.sub(r"\n{3,}", "\n\n", text).strip()


def first_heading(text: str) -> str:
    in_fence = False
    for line in text.split("\n"):
        if FENCE_RE.match(line):
            in_fence = not in_fence
            continue
        if in_fence:
            continue
        m = HEADING_RE.match(line)
        if m:
            title = re.sub(r"[`*_]", "", m.group(1)).strip()
            low = title.lower()
            code_artifact = (
                "coding:" in low
                or "utf-8" in low
                or low.startswith(("-*-", "--", "!"))
                or len(title) < 4
            )
            if title and low not in GENERIC_TITLES and not code_artifact:
                return title[:MAX_TITLE_CHARS]
    return ""


def summary_of(text: str, title: str) -> str:
    in_fence = False
    parts: list[str] = []
    for raw in text.split("\n"):
        line = raw.strip()
        if FENCE_RE.match(line):
            if parts:
                break
            in_fence = not in_fence
            continue
        if in_fence or not line or line.startswith("#") or line.startswith("|"):
            if parts:
                break
            continue
        if line.startswith(("- ", "* ", "> ")):
            line = line[2:].strip()
        line = re.sub(r"[`*_]", "", line)
        parts.append(line)
        if len(" ".join(parts)) >= MAX_SUMMARY_CHARS:
            break
    summary = " ".join(parts).strip()
    if not summary or summary == title:
        summary = re.sub(r"\s+", " ", re.sub(r"[`*_#]", "", text)).strip()
    if len(summary) > MAX_SUMMARY_CHARS:
        summary = summary[: MAX_SUMMARY_CHARS - 1].rstrip() + "…"
    return summary


def classify(title: str, text: str) -> str:
    probe = (title + "\n" + text[:6000]).lower()
    for category, markers in CATEGORY_RULES:
        if any(marker in probe for marker in markers):
            return category
    return "web"


def tags_of(title: str, text: str, category: str) -> list[str]:
    probe = (title + "\n" + text[:12000]).lower()
    tags = [category]
    for tag in TAG_KEYWORDS:
        if tag in probe:
            tags.append(tag)
    for cve in CVE_RE.findall(text[:30000]):
        tags.append("cve:" + cve.lower())
    seen: set[str] = set()
    out: list[str] = []
    for tag in tags:
        if tag not in seen:
            seen.add(tag)
            out.append(tag)
        if len(out) >= 12:
            break
    return out


def iter_docs(source: Path):
    for folder in sorted(p for p in source.iterdir() if p.is_dir()):
        docs = sorted(
            f for f in folder.rglob("*.md")
            if f.is_file() and not f.is_symlink() and not any(part.startswith(".") for part in f.relative_to(folder).parts)
        )
        for doc in docs:
            yield folder, doc


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--source", required=True, type=Path, help="directory containing POC folders (redteam/pocs)")
    ap.add_argument("--out", required=True, type=Path, help="output JSON file")
    ap.add_argument("--report", type=Path, help="optional JSON report with skipped counts")
    args = ap.parse_args()

    source = args.source.resolve()
    if not source.is_dir():
        ap.error(f"source directory does not exist: {source}")

    entries: list[dict[str, object]] = []
    seen_hashes: set[str] = set()
    skipped = Counter()
    source_folders = 0

    for folder, doc in iter_docs(source):
        source_folders += 1
        try:
            raw = doc.read_bytes()
        except OSError:
            skipped["unreadable"] += 1
            continue
        if len(raw) > MAX_DOC_BYTES:
            skipped["too_large"] += 1
            continue
        try:
            text = raw.decode("utf-8")
        except UnicodeDecodeError:
            skipped["not_utf8"] += 1
            continue
        if "\x00" in text:
            skipped["binary"] += 1
            continue
        text = sanitize(text)
        text = normalize_for_hash(text)
        if len(text) < 80:
            skipped["too_short"] += 1
            continue
        if len(text) > MAX_CONTENT_CHARS:
            text = text[:MAX_CONTENT_CHARS].rstrip() + "\n\n[truncated by pocpack builder]"
            skipped["truncated"] += 1
        digest = hashlib.sha256(text.encode("utf-8")).hexdigest()
        if digest in seen_hashes:
            skipped["duplicate"] += 1
            continue
        seen_hashes.add(digest)
        folder_title = re.sub(r"\s+", " ", folder.name).strip()
        heading = first_heading(text)
        title = heading if heading else folder_title
        if title.lower() in GENERIC_TITLES:
            title = folder_title
        category = classify(title + " " + folder_title, text)
        entries.append({
            "id": "poc-" + digest[:12],
            "title": title,
            "category": category,
            "tags": tags_of(title + " " + folder_title, text, category),
            "summary": summary_of(text, title),
            "content": text,
            "source": doc.relative_to(source).as_posix(),
            "content_sha256": digest,
        })

    entries.sort(key=lambda e: (str(e["category"]), str(e["title"]).lower(), str(e["id"])))
    pack = {
        "format": FORMAT,
        "generated_at": date.today().isoformat(),
        "source": "Markdown methodology documents from the ARTEX 0.4.5 win-x64 red-team POC collection; executable scripts and payload files are intentionally excluded.",
        "count": len(entries),
        "entries": entries,
    }
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.write_text(json.dumps(pack, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    report = {
        # Keep the committed report free of machine-local absolute paths.
        "source": source.name,
        "output": args.out.name,
        "documents_seen": source_folders,
        "entries": len(entries),
        "skipped": dict(skipped),
        "categories": dict(sorted(Counter(str(e["category"]) for e in entries).items())),
    }
    if args.report:
        args.report.parent.mkdir(parents=True, exist_ok=True)
        args.report.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(report, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
