import sys
from pypdf import PdfReader

src, out = sys.argv[1], sys.argv[2]
r = PdfReader(src)
lines = []
print("PAGES", len(r.pages))
for i, p in enumerate(r.pages, 1):
    try:
        t = p.extract_text() or ""
    except Exception as e:
        t = f"[extract error {e}]"
    lines.append(f"\n===== PAGE {i} =====\n" + t)
text = "".join(lines)
with open(out, "w", encoding="utf-8") as f:
    f.write(text)
print("WROTE", out, len(text))
