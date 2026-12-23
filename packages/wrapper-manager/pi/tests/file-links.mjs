// node --experimental-strip-types packages/wrapper-manager/pi/tests/file-links.mjs
import assert from "node:assert/strict";
import { linkPaths } from "../extensions/file-links.ts";

const files = { "src/store.go": "/w/src/store.go", "main.go": "/w/main.go", "/abs/a b(1).md": "/abs/a b(1).md", "~/x.lua": "/h/x.lua", "./go.mod": "/w/go.mod" };
const find = (path) => files[path];
const same = (text) => assert.equal(linkPaths(text, find), text);
const is = (text, want) => assert.equal(linkPaths(text, find), want);

is("See src/store.go:12.", "See [src/store.go:12](nvim-beside:///w/src/store.go#L12).");
is("in `src/store.go:12-20`, and", "in [`src/store.go:12-20`](nvim-beside:///w/src/store.go#L12), and");
is("(main.go:3:7)", "([main.go:3:7](nvim-beside:///w/main.go#L3))");
is("Read src/store.go.", "Read [src/store.go](nvim-beside:///w/src/store.go).");
is("~/x.lua:4 and ./go.mod:1", "[~/x.lua:4](nvim-beside:///h/x.lua#L4) and [./go.mod:1](nvim-beside:///w/go.mod#L1)");
is("| src/store.go:1 | x |", "| [src/store.go:1](nvim-beside:///w/src/store.go#L1) | x |");

same("main.go is a word here"); // No line, no directory.
same("missing.go:12 and at 12:30, ratio 3/4, v1.2.3");
same("[src/store.go:12](https://example.com)");
same("https://example.com/src/store.go:12");
same("```go\nsrc/store.go:12\n```");
same("x `a := src/store.go:12` y"); // Code that only contains a path.
is("```\nsrc/store.go:1\n```\nsrc/store.go:2", "```\nsrc/store.go:1\n```\n[src/store.go:2](nvim-beside:///w/src/store.go#L2)");
console.log("file-links: ok");
