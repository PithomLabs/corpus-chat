// Corpus Chat UI: plain DOM, no framework, no innerHTML.
const messagesEl = document.getElementById("messages");
const form = document.getElementById("composer");
const input = document.getElementById("input");
const send = document.getElementById("send");
const reset = document.getElementById("reset");
const errorEl = document.getElementById("error");

let history = [];

function bubble(role, text) {
  const div = document.createElement("div");
  div.className = "msg " + role;
  div.textContent = text; // model and user text are never HTML
  messagesEl.appendChild(div);
  messagesEl.scrollTop = messagesEl.scrollHeight;
  return div;
}

function showError(text) {
  errorEl.textContent = text;
  errorEl.hidden = false;
}

function meta(text) {
  const div = document.createElement("div");
  div.className = "meta";
  div.textContent = text;
  messagesEl.appendChild(div);
  messagesEl.scrollTop = messagesEl.scrollHeight;
}

function usageLine(usage, cost) {
  const n = (x) => (x || 0).toLocaleString();
  const cached = usage.cached_tokens ? ", " + n(usage.cached_tokens) + " cached" : "";
  const dollars = typeof cost === "number" ? "~$" + cost.toFixed(4) : "cost unavailable";
  return dollars + " · " + n(usage.prompt_tokens) + " in" + cached + " · " + n(usage.completion_tokens) + " out";
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const text = input.value.trim();
  if (!text || send.disabled) return;
  errorEl.hidden = true;
  bubble("user", text);
  history.push({ role: "user", content: text });
  input.value = "";
  send.disabled = true;
  const pending = bubble("assistant pending", "Thinking...");
  try {
    const res = await fetch("/api/chat", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ messages: history }),
    });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) {
      pending.remove();
      history.pop();
      const detail = body.error && body.error.message ? body.error.message : "request failed (" + res.status + ")";
      showError(detail);
      return;
    }
    pending.remove();
    bubble("assistant", body.reply);
    if (body.usage) meta(usageLine(body.usage, body.cost_usd));
    history.push({ role: "assistant", content: body.reply });
  } catch (err) {
    pending.remove();
    history.pop();
    showError("network error: " + err.message);
  } finally {
    send.disabled = false;
    input.focus();
  }
});

reset.addEventListener("click", () => {
  history = [];
  messagesEl.replaceChildren();
  errorEl.hidden = true;
  input.value = "";
  input.focus();
});
