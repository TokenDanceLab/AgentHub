"use client";

import React, { useState, useCallback } from "react";
import { Copy, Check } from "lucide-react";

/* ------------------------------------------------------------------ */
/*  Syntax token types                                                 */
/* ------------------------------------------------------------------ */

type TokenType =
  | "keyword"
  | "string"
  | "comment"
  | "number"
  | "function"
  | "type"
  | "operator"
  | "punctuation"
  | "plain";

interface Token {
  type: TokenType;
  value: string;
}

/* ------------------------------------------------------------------ */
/*  Language-specific token rules                                      */
/* ------------------------------------------------------------------ */

interface TokenRule {
  regex: RegExp;
  type: TokenType;
}

function getTokenRules(lang: string): TokenRule[] {
  const rules: TokenRule[] = [];

  // --- Comments (before everything else) ---
  if (lang === "bash" || lang === "sh" || lang === "yaml" || lang === "yml") {
    rules.push({ regex: /^#[^\n]*/, type: "comment" });
  } else {
    rules.push({ regex: /^\/\/[^\n]*/, type: "comment" });
    rules.push({ regex: /^\/\*[\s\S]*?\*\//, type: "comment" });
  }

  // --- Strings (before keywords) ---
  rules.push({ regex: /^"(?:\\.|[^"\\])*"/, type: "string" });
  rules.push({ regex: /^'(?:\\.|[^'\\])*'/, type: "string" });
  rules.push({ regex: /^`[^`]*`/, type: "string" });

  // --- Numbers ---
  rules.push({ regex: /^\b0[xX][0-9a-fA-F_]+\b/, type: "number" });
  rules.push({ regex: /^\b0[oO][0-7_]+\b/, type: "number" });
  rules.push({ regex: /^\b0[bB][01_]+\b/, type: "number" });
  rules.push({
    regex: /^\b\d+\.?\d*(?:[eE][+-]?\d+)?\b/,
    type: "number",
  });

  // --- Keywords ---
  if (
    lang === "javascript" ||
    lang === "typescript" ||
    lang === "js" ||
    lang === "ts"
  ) {
    rules.push({
      regex:
        /^\b(?:const|let|var|function|return|if|else|for|while|import|export|from|class|extends|new|this|async|await|try|catch|throw|typeof|instanceof|in|of|default|switch|case|break|continue|do|yield|as|interface|type|enum|namespace|declare|module|implements|abstract|static|private|public|protected|readonly|get|set|super|void|null|undefined|true|false|NaN|Infinity)\b/,
      type: "keyword",
    });
  } else if (lang === "go") {
    rules.push({
      regex:
        /^\b(?:break|case|chan|const|continue|default|defer|else|fallthrough|for|func|go|goto|if|import|interface|map|package|range|return|select|struct|switch|type|var|nil|true|false|iota|make|new|append|len|cap|close|delete|panic|recover|copy|print|println|real|imag|complex)\b/,
      type: "keyword",
    });
  } else if (lang === "bash" || lang === "sh") {
    rules.push({
      regex:
        /^\b(?:if|then|else|elif|fi|for|while|do|done|case|esac|in|function|return|local|export|declare|typeset|readonly|source|alias|unalias|unset|shift|trap|exit|echo|printf|read|cd|pwd|ls|mkdir|rm|cp|mv|cat|grep|sed|awk|chmod|chown|find|docker|git|go|npm|yarn|npx|curl|wget|tar|gzip|gunzip|chroot|mount|umount|ps|kill|sleep|wait|exec|eval|set|shopt|test|true|false|null)\b/,
      type: "keyword",
    });
    rules.push({ regex: /^--?[a-zA-Z][\w-]*/, type: "operator" });
    rules.push({ regex: /^\$\{?\w+\}?/, type: "function" });
  }

  // --- Types (after keywords) ---
  if (lang === "typescript" || lang === "ts") {
    rules.push({
      regex:
        /^\b(?:string|number|boolean|void|any|unknown|never|object|symbol|bigint|Promise|Array|Map|Set|Record|Partial|Required|Readonly|Pick|Omit|Exclude|Extract|NonNullable|ReturnType|Parameters|Awaited|Date|RegExp|Error|HTMLElement|Element|Node|Event|Response|Request|Headers|URL|FormData|Blob|File)\b/,
      type: "type",
    });
  }
  if (lang === "go") {
    rules.push({
      regex:
        /^\b(?:string|int|int8|int16|int32|int64|uint|uint8|uint16|uint32|uint64|float32|float64|complex64|complex128|bool|byte|rune|error|any|comparable)\b/,
      type: "type",
    });
  }
  if (lang === "yaml" || lang === "yml") {
    rules.push({ regex: /^[\w.-]+(?=\s*:)/, type: "function" });
    rules.push({
      regex: /^\b(?:true|false|yes|no|on|off|null|~)\b/,
      type: "keyword",
    });
  }
  if (lang === "json") {
    rules.push({ regex: /^"(?:\\.|[^"\\])*"(?=\s*:)/, type: "function" });
    rules.push({
      regex: /^\b(?:true|false|null)\b/,
      type: "keyword",
    });
  }

  // --- Function calls ---
  if (
    lang !== "bash" &&
    lang !== "sh" &&
    lang !== "yaml" &&
    lang !== "yml" &&
    lang !== "json"
  ) {
    rules.push({ regex: /^\b[a-zA-Z_]\w*(?=\s*\()/, type: "function" });
  }

  // --- Operators ---
  rules.push({
    regex:
      /^(?:=>|===|!==|==|!=|<=|>=|&&|\|\||<<|>>|:=|\+=|-=|\*=|\/=|%=|&=|\|=|\^=|<<=|>>=|&&=|\|\|=|\?\?=|\.\.\.|\*\*|->)/,
    type: "operator",
  });
  rules.push({ regex: /^[+\-*/%=<>!&|^~?:]+/, type: "operator" });

  // --- Punctuation ---
  rules.push({ regex: /^[{}[\](),;.]/, type: "punctuation" });

  // --- Catch-all identifier ---
  if (
    lang !== "bash" &&
    lang !== "sh" &&
    lang !== "yaml" &&
    lang !== "yml" &&
    lang !== "json"
  ) {
    rules.push({ regex: /^\b[a-zA-Z_]\w*\b/, type: "plain" });
  }

  // --- Whitespace ---
  rules.push({ regex: /^\s+/, type: "plain" });

  // --- Any other character ---
  rules.push({ regex: /^./, type: "plain" });

  return rules;
}

export function tokenize(code: string, lang: string): Token[] {
  const normalized = lang.toLowerCase();
  const rules = getTokenRules(normalized);
  const tokens: Token[] = [];
  let pos = 0;

  while (pos < code.length) {
    const remaining = code.slice(pos);
    let matched = false;

    for (const rule of rules) {
      const match = remaining.match(rule.regex);
      if (match && match.index === 0) {
        const value = match[0];
        if (value.length > 0) {
          tokens.push({ type: rule.type, value });
          pos += value.length;
          matched = true;
          break;
        }
      }
    }

    if (!matched) {
      tokens.push({ type: "plain", value: remaining[0] });
      pos += 1;
    }
  }

  // Merge adjacent plain tokens
  const merged: Token[] = [];
  for (const t of tokens) {
    if (
      merged.length > 0 &&
      merged[merged.length - 1].type === "plain" &&
      t.type === "plain"
    ) {
      merged[merged.length - 1].value += t.value;
    } else {
      merged.push(t);
    }
  }

  return merged;
}

/* ------------------------------------------------------------------ */
/*  Language labels                                                    */
/* ------------------------------------------------------------------ */

const LANGUAGE_LABELS: Record<string, string> = {
  go: "Go",
  javascript: "JavaScript",
  js: "JavaScript",
  typescript: "TypeScript",
  ts: "TypeScript",
  tsx: "TSX",
  jsx: "JSX",
  bash: "Bash",
  sh: "Shell",
  yaml: "YAML",
  yml: "YAML",
  json: "JSON",
  python: "Python",
  py: "Python",
  rust: "Rust",
  rs: "Rust",
  sql: "SQL",
  dockerfile: "Dockerfile",
  docker: "Docker",
  markdown: "Markdown",
  md: "Markdown",
  text: "Text",
  txt: "Text",
};

/* ------------------------------------------------------------------ */
/*  Token class mapping                                                */
/* ------------------------------------------------------------------ */

/** TokenDance design-token colors for docs code blocks. */
const TOKEN_COLORS: Record<TokenType, React.CSSProperties> = {
  keyword: { color: "var(--code-keyword)" },
  string: { color: "var(--code-string)" },
  comment: { color: "var(--code-comment)", fontStyle: "italic" },
  number: { color: "var(--code-number)" },
  function: { color: "var(--code-function)" },
  type: { color: "var(--code-type)" },
  operator: { color: "var(--code-operator)" },
  punctuation: { color: "var(--code-punctuation)" },
  plain: { color: "var(--code-plain)" },
};

function getTokenStyle(type: TokenType): React.CSSProperties {
  return TOKEN_COLORS[type] ?? TOKEN_COLORS.plain;
}

/* ------------------------------------------------------------------ */
/*  CodeBlock component                                                */
/* ------------------------------------------------------------------ */

export async function copyToClipboard(text: string): Promise<boolean> {
  if (typeof navigator === "undefined" || !navigator.clipboard?.writeText) {
    return false;
  }

  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

export function CodeBlock({
  language,
  code,
}: {
  language: string;
  code: string;
}) {
  const [copied, setCopied] = useState(false);
  const lang = language.toLowerCase();
  const label = LANGUAGE_LABELS[lang] ?? (lang || "Code");
  const tokens = tokenize(code, lang);

  const handleCopy = useCallback(async () => {
    if (await copyToClipboard(code)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  }, [code]);

  return (
    <div className="docs-code-block mb-6 overflow-hidden rounded-xl">
      {/* Header */}
      <div className="docs-code-header flex items-center justify-between px-4 py-2">
        <span className="docs-code-label select-none font-mono text-[11px]">
          {label}
        </span>
        <button
          type="button"
          onClick={handleCopy}
          className={copied ? "docs-code-copy is-copied" : "docs-code-copy"}
        >
          {copied ? (
            <Check className="size-3" />
          ) : (
            <Copy className="size-3" />
          )}
          <span>{copied ? "Copied!" : "Copy"}</span>
        </button>
      </div>

      {/* Code body */}
      <pre className="docs-code-pre overflow-x-auto p-4 font-mono text-[13px] leading-relaxed">
        <code>
          {tokens.map((token, i) => (
            <span key={i} style={getTokenStyle(token.type)}>
              {token.value}
            </span>
          ))}
        </code>
      </pre>
    </div>
  );
}
