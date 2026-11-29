/**
 * CodeMirror for an app's YAML (the rule editor's YAML tab): highlighting in our tokens, line numbers, nothing more.
 * Imported only where it is shown.
 */
import { yaml } from '@codemirror/lang-yaml';
import { syntaxHighlighting } from '@codemirror/language';
import { EditorState } from '@codemirror/state';
import { EditorView } from '@codemirror/view';
import { basicSetup } from 'codemirror';
import { highlight, theme } from './codemirror';

export interface YamlView {
	setText(text: string): void;
	destroy(): void;
}

/** Creates an editor in parent; onchange hears every edit. */
export function createYamlEditor(parent: HTMLElement, doc: string, readOnly: boolean, label: string, onchange: (text: string) => void): YamlView {
	const view = new EditorView({
		parent,
		state: EditorState.create({
			doc,
			extensions: [
				basicSetup,
				yaml(),
				theme,
				EditorView.theme({ '.cm-scroller': { minHeight: '18rem', maxHeight: '36rem' } }),
				syntaxHighlighting(highlight),
				EditorState.readOnly.of(readOnly),
				EditorView.contentAttributes.of({ 'aria-label': label }),
				EditorView.updateListener.of((u) => {
					if (u.docChanged) onchange(u.state.doc.toString());
				})
			]
		})
	});
	return {
		setText(text) {
			if (text !== view.state.doc.toString()) view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } });
		},
		destroy() {
			view.destroy();
		}
	};
}
