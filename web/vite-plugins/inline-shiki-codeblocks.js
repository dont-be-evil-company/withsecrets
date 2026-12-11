import { mdsvexShiki } from '@mistweaverco/mdsvex-shiki';

const highlighterOptions = {
	displayLanguage: true,
	displayPath: true,
	shikiOptions: {
		langs: /** @type {const} */ ([
			'bash',
			'yaml',
			'json',
			'javascript',
			'python',
			'powershell',
			'docker'
		])
	}
};

/** @type {Awaited<ReturnType<typeof mdsvexShiki>> | undefined} */
let highlight;

async function getHighlight() {
	if (!highlight) {
		highlight = await mdsvexShiki(highlighterOptions);
	}
	return highlight;
}

function unescapeCodeTemplateSource(raw) {
	return raw.replace(/\\`/g, '`').replace(/\\\$\{/g, '${');
}

/**
 * Template-literal CodeBlocks only. A quoted `code="..."` tag must not stretch
 * the match forward to the next `code={\`...\`}` tag, or the replacement deletes
 * the markup in between.
 * @param {string} code
 */
function findTemplateCodeBlocks(code) {
	/** @type {{ index: number, len: number, lang: string, between: string, raw: string }[]} */
	const blocks = [];
	const startRe = /<CodeBlock\b/g;
	let match;
	while ((match = startRe.exec(code)) !== null) {
		const start = match.index;
		const found = readTemplateCodeBlock(code, start);
		if (!found) continue;
		blocks.push(found);
		startRe.lastIndex = start + found.len;
	}
	return blocks;
}

/**
 * @param {string} code
 * @param {number} start index of `<CodeBlock`
 * @returns {{ index: number, len: number, lang: string, between: string, raw: string } | null}
 */
function readTemplateCodeBlock(code, start) {
	const codeAttr = 'code={`';
	let i = start + '<CodeBlock'.length;
	while (i < code.length) {
		if (code.startsWith('/>', i)) return null;
		if (code.startsWith('code="', i)) return null;
		if (code.startsWith(codeAttr, i)) {
			const contentStart = i + codeAttr.length;
			const tick = findUnescapedBacktick(code, contentStart);
			if (tick < 0 || code[tick + 1] !== '}') return null;
			const close = /^\s*\/>/.exec(code.slice(tick + 2));
			if (!close) return null;
			const head = code.slice(start, i);
			const langMatch = /lang="([^"]+)"/.exec(head);
			if (!langMatch) return null;
			const end = tick + 2 + close[0].length;
			return {
				index: start,
				len: end - start,
				lang: langMatch[1],
				between: head.slice(langMatch.index + langMatch[0].length),
				raw: code.slice(contentStart, tick)
			};
		}
		i++;
	}
	return null;
}

/**
 * @param {string} code
 * @param {number} from
 */
function findUnescapedBacktick(code, from) {
	for (let i = from; i < code.length; i++) {
		if (code[i] === '\\') {
			i++;
			continue;
		}
		if (code[i] === '`') return i;
	}
	return -1;
}

/**
 * Inlines {@mistweaverco/mdsvex-shiki} output at build time so prerendered HTML
 * contains real highlights.
 * @param {import('rollup').Plugin}
 * @returns {import('rollup').Plugin}
 */
export function inlineShikiCodeblocks() {
	return {
		name: 'inline-shiki-codeblocks',
		// enforce: "pre",
		async transform(code, id) {
			if (!id.includes('/routes/') || !id.endsWith('.svelte')) return null;
			if (!code.includes('<CodeBlock')) return null;

			const h = await getHighlight();
			const matches = findTemplateCodeBlocks(code);
			if (matches.length === 0) return null;

			const replacements = [];
			for (const match of matches) {
				const { lang, between, raw } = match;
				const full = code.slice(match.index, match.index + match.len);
				const metaMatch = /meta="([^"]*)"/.exec(between);
				const meta = metaMatch ? metaMatch[1] : undefined;
				const source = unescapeCodeTemplateSource(raw);
				const html = await h(source, lang, meta);
				const htmlExpr = '{@html ' + JSON.stringify(html) + '}';
				const replacement = `<div class="mb-0">${htmlExpr}</div>`;
				replacements.push({
					index: match.index,
					len: full.length,
					replacement
				});
			}

			replacements.sort((a, b) => b.index - a.index);
			let out = code;
			for (const { index, len, replacement } of replacements) {
				out = out.slice(0, index) + replacement + out.slice(index + len);
			}

			if (!out.includes('<CodeBlock')) {
				out = out.replace(/^\s*import CodeBlock from '\$lib\/CodeBlock\.svelte';\n?/m, '');
				out = out.replace(/^\s*import CodeBlock from "\$lib\/CodeBlock\.svelte";\n?/m, '');
			}

			return { code: out, map: null };
		}
	};
}
