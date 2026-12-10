# UI catalogues

`<tag>.json` maps each English source text (the key; `context\u0004text`
for `i18n.X`) to its translation. `en.json` stays empty. Every locale has
every key the sources use (`TestKeyParity`), with the same format verbs
and the same markup: `{name}`, `[pause …]`, `[[`/`]]`, `[voice:`,
`[emphasis]`/`[spell]`/`[laughter]`, `` `code` `` spans and line breaks.
Labels never end in "…" (`TestNoEllipsisLabels`).

## Japanese (ja) style and glossary

Thread #173. Style follows Apple's macOS Japanese: sentences in です/ます,
short noun or verb labels for buttons and menus (書き出す, 取り消す, 設定),
katakana loanwords where Apple uses them. No space between Japanese and
Latin words or numbers (「Macで」, 「3件」, 「APIキー」); full-width
（）：、。 and 「」 for quoted UI names (「設定」→「モデルと通信」).
Counts never take a plural form: `i18n.N` uses the "other" text.

| English | 日本語 | note |
|---|---|---|
| voice (a saved/built-in voice) | ボイス | 声 only for a person's real voice (あなたの声, 話者自身の声) |
| My voices / Discover voices / Mine / Discover | マイボイス / ボイスを探す / マイボイス / 探す | |
| take | テイク | |
| Text to speech | テキスト読み上げ | tile: 読み上げ |
| Speech to text, Transcribe, transcript | 文字起こし | |
| Dub, dubbing | 吹き替え | verb: 吹き替える |
| Voice isolator, Isolate | ボイス分離, 分離 | stems: ステム |
| Stories | ストーリー | |
| Audiobook | オーディオブック | |
| Studio | スタジオ | |
| Clone, Quick clone | クローン, クイッククローン | |
| Design (a voice) | デザイン, ボイスデザイン | |
| reference (clip) | 参照音声, 参照クリップ | |
| Cast (noun), cast (verb) | キャスト, 配役する | Auto-cast: 自動キャスト |
| narrator, narration | ナレーター, 地の文 / ナレーション | |
| speaker, character | 話者, キャラクター | |
| dialogue passage / whole dialogue | 会話パート / 会話全体 | the markup tag stays `[dialogue]` |
| direction (performance note), AI director | 演技指示 / 演出, AIディレクター | |
| Watermark | 透かし (不可視の透かし) | |
| Assets | 素材 | |
| Projects, Library | プロジェクト, ライブラリ | |
| Export, Import | 書き出す, 読み込む | |
| Render | レンダリング | |
| Preview (listen) | 試聴 | |
| Dictation | 音声入力 | as macOS |
| Writing help | 文章アシスト | |
| Integrations, Developers | 連携, 開発者 | |
| Models & network | モデルと通信 | short enough for the Settings sidebar at the minimum width |
| agent | エージェント | |
| Keychain, Finder | キーチェーン, Finder | |
| Local API | ローカルAPI | |
| licence | ライセンス | |
| workflow, step, item | ワークフロー, ステップ, 項目 | |
| Undo, Redo, Cut, Copy, Paste | 取り消す, やり直す, カット, コピー, ペースト | |

Model names (`model name\u0004…`) are translated as short descriptive
names; brand and product names stay as they are (AudioSmith, VOICEVOX,
AivisSpeech, Qwen3, Kokoro, ffmpeg, Twilio, Hugging Face…).

## Spanish (es) style and glossary

Thread #185. Neutral international Spanish (Spain & Latin America),
following Apple's macOS Spanish conventions: *tú* form, infinitives or
concise nouns for actions/menus (`Exportar`, `Cancelar`, `Ajustes`),
sentence case, and standard Spanish punctuation (`¿…?`, `¡…!`).
`i18n.N` uses the singular (`one`) text when `n == 1` and plural (`other`)
otherwise.

| English | Español | note |
|---|---|---|
| Text to speech | Texto a voz | |
| Speech to text, Transcribe, transcript | Transcripción, Transcribir | |
| Voice cloning, Clone, Quick clone | Clonación de voz, Clonar, Clonación rápida | |
| Voice design, Design | Diseño de voz, Diseñar | |
| Dub, dubbing | Doblaje, Doblar | |
| Voice isolator, Isolate | Separación vocal, Separar voz | |
| Audiobook | Audiolibro | |
| Stories | Historias | |
| Studio | Estudio | |
| Voices, My voices, Discover voices | Voces, Mis voces, Explorar voces | |
| take | toma | plural: tomas |
| Cast (noun), Auto-cast | Reparto, Reparto automático | |
| narrator, narration | narrador, narración | |
| speaker, character | hablante, personaje | |
| direction, AI director | dirección, director IA | |
| Watermark | Marca de agua | |
| Assets, Projects, Library | Recursos, Proyectos, Biblioteca | |
| Settings, Models & network | Ajustes, Modelos y red | concise for Settings sidebar |
| Dictation | Dictado | as macOS |
| Writing help | Asistente de escritura | |
| Integrations, Developers | Integraciones, Desarrolladores | |
| Keychain, Finder | Llavero, Finder | |
| Local API | API local | |
| Undo, Redo, Cut, Copy, Paste | Deshacer, Rehacer, Cortar, Copiar, Pegar | |
