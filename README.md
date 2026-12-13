# Corpus Chat

Ask questions about a folder of documents, notes or code, and get answers based on the complete text.

## Download

Get the latest version from the Releases page:

**https://github.com/PithomLabs/corpus-chat/releases**

There is no installer: download the one file for your computer.

| Your computer | File to download |
|---|---|
| Mac with Apple Silicon | `corpus-chat-darwin-arm64` |
| Mac with Intel chip | `corpus-chat-darwin-amd64` |
| Linux | `corpus-chat-linux-amd64` |

You also need a SubQ API key from https://console.subq.ai.

## Run it

> [!IMPORTANT]
> **Always choose your folder on purpose.** If you do not specify a corpus/input folder — `--input`, `--corpus-dir`, or `--source-dir` — Corpus Chat defaults to the folder it is running/launched from (the current folder). Everything in that folder will be read, and sent to SubQ when you ask a question. If that's not the folder you meant, stop it and start again with `--input` pointing to the right folder.

### macOS

1. Open Terminal in the folder where you downloaded the file.
2. Replace `corpus-chat-darwin-arm64` with the file you downloaded:

   ```sh
   xattr -d com.apple.quarantine corpus-chat-darwin-arm64
   chmod +x corpus-chat-darwin-arm64
   export SUBQ_API_KEY="your key"
   ./corpus-chat-darwin-arm64
   ```

If macOS blocks the app, open **System Settings → Privacy & Security** and allow it.

### Linux

```sh
chmod +x corpus-chat-linux-amd64
export SUBQ_API_KEY="your key"
./corpus-chat-linux-amd64
```

Then open **http://127.0.0.1:8088** in your browser.

It starts with the folder you launched it from. To choose another folder, add `--input`, for example:

```sh
./corpus-chat-linux-amd64 --input ~/Documents/research
```

## What it does

- Reads the text files in your folder: documents, notes, code, logs, CSV and similar.
- Skips pictures, PDFs, Word/Excel files, programs, files over 5 MB, and anything that looks like a password or key.
- Sends the whole folder as context, so answers can connect details from different files.
- Keeps nothing after you close it: the conversation lives only in your browser tab.

## Privacy

- When you ask a question, the text of your folder is sent to SubQ. Do not point it at secrets or data you may not share.
- Your API key stays on your computer; the browser never sees it.
- No account, no database, no tracking.

## Trim your folder first (optional)

`your-source-to-prompt.html` is a small helper page:

1. Open it in **Chrome**.
2. Choose your folder.
3. Untick the files you do not want.
4. Point Corpus Chat at what remains.

It comes from https://github.com/Dicklesworthstone/your-source-to-prompt.html and is included here only for convenience and usefulness. All credit goes to its author.

## If something goes wrong

| Message | What to do |
|---|---|
| `SUBQ_API_KEY is not configured` | Set the key again in the same window, then restart the program |
| `does not fit the SubQ context window` | Use a smaller folder, or trim it with the helper page |
| `no files were ingested` | Every file was excluded — the message lists why (see the startup log for exclusions too). Point `--input` at text files under the per-file cap, or split large files |
| `rate_limited` | Wait a few seconds and try again |
| Security warning on Windows or macOS | Allow the app (see above) |

## License

MIT

Copyright (c) 2026 Pithom Labs

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
