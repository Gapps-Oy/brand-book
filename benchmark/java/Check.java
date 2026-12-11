import java.io.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.*;

/**
 * Java port of gapps-brand/scripts/check_text.py (check only, no --fix).
 * Usage: java -cp DIR Check --rules DIR [--json] FILE...
 * Threads: all processors by default, -Dcheck.threads=N to override (1 forces one worker).
 */
public final class Check {
    static final String IGNORE = "check-text: ignore";
    static final String FINNISH_HEADING = "(?=#+\\s.*[äöåÄÖÅ])";
    // Python's \w is L*, Nd, Nl, No and underscore; \s is str.isspace().
    static final String W = "\\p{L}\\p{N}_";
    static final String WS = "\\x09-\\x0d\\x1c-\\x20\\x85\\xa0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000";
    static final String BOUND = "(?:(?<=[" + W + "])(?![" + W + "])|(?<![" + W + "])(?=[" + W + "]))";
    static final String NBOUND = "(?:(?<=[" + W + "])(?=[" + W + "])|(?<![" + W + "])(?![" + W + "]))";
    static final Pattern CROSSES = Pattern.compile("\\\\s|\\[\\^|\\\\W");
    static final Pattern MASK = Pattern.compile("`[^`\\n]+`|\\]\\([^)\\n]*\\)|<?https?://[^" + WS + ">)]+>?|<!--.*?-->", Pattern.UNIX_LINES);
    static final Pattern LANG_FI = Pattern.compile(tr("^lang:\\s*fi\\s*$"), Pattern.MULTILINE | Pattern.UNIX_LINES);

    interface Pre { boolean test(String t, String f); }

    static final class Rule {
        String id, message, suggestion, severity;
        boolean vocabulary, whole, hasOsuma;
        String[] src = new String[2];
        volatile Pattern[] pat = new Pattern[2];
        Pre pre;
        int index;

        Pattern get(int fi) {
            Pattern p = pat[fi];
            if (p == null) {
                synchronized (this) {
                    p = pat[fi];
                    if (p == null) {
                        p = Pattern.compile(src[fi], Pattern.UNIX_LINES | (whole ? Pattern.MULTILINE : 0));
                        pat[fi] = p;
                    }
                }
            }
            return p;
        }
    }

    static final class Finding {
        String file, severity, rule, match, message, suggestion;
        int line, column, order;
    }

    static final class Rules {
        List<Rule> all = new ArrayList<>();
        List<Rule> vocab = new ArrayList<>();
        List<Rule> regex = new ArrayList<>();
        volatile Pattern vocabPat;
        String[] prefixes = new String[0];
        String vocabSrc;

        Pattern vocabPattern() {
            Pattern p = vocabPat;
            if (p == null) {
                synchronized (this) {
                    p = vocabPat;
                    if (p == null) {
                        p = Pattern.compile(vocabSrc, Pattern.CASE_INSENSITIVE | Pattern.UNICODE_CASE | Pattern.UNIX_LINES);
                        vocabPat = p;
                    }
                }
            }
            return p;
        }
    }

    // ---- Python regex to java.util.regex ----
    static String tr(String p) {
        p = p.replace("(?P<", "(?<").replace("(?i)", "(?iu)");
        StringBuilder b = new StringBuilder(p.length() + 64);
        boolean inC = false;
        for (int i = 0; i < p.length(); i++) {
            char c = p.charAt(i);
            if (c == '\\' && i + 1 < p.length()) {
                char n = p.charAt(++i);
                switch (n) {
                    case 'w': b.append(inC ? W : "[" + W + "]"); break;
                    case 's': b.append(inC ? WS : "[" + WS + "]"); break;
                    case 'W': if (inC) throw new IllegalArgumentException(p); b.append("[^" + W + "]"); break;
                    case 'S': if (inC) throw new IllegalArgumentException(p); b.append("[^" + WS + "]"); break;
                    case 'd': b.append("\\p{Nd}"); break;
                    case 'D': b.append("\\P{Nd}"); break;
                    case 'b': b.append(inC ? "\\x08" : BOUND); break;
                    case 'B': b.append(NBOUND); break;
                    default: b.append('\\').append(n);
                }
                continue;
            }
            if (c == '[' && !inC) inC = true;
            else if (c == ']' && inC) inC = false;
            b.append(c);
        }
        return b.toString();
    }

    static String esc(String s) {
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c < 128 && !Character.isLetterOrDigit(c) && c != '_') b.append('\\');
            b.append(c);
        }
        return b.toString();
    }

    static boolean isPyWord(int cp) {
        if (cp == '_') return true;
        switch (Character.getType(cp)) {
            case Character.UPPERCASE_LETTER: case Character.LOWERCASE_LETTER: case Character.TITLECASE_LETTER:
            case Character.MODIFIER_LETTER: case Character.OTHER_LETTER: case Character.DECIMAL_DIGIT_NUMBER:
            case Character.LETTER_NUMBER: case Character.OTHER_NUMBER: return true;
            default: return false;
        }
    }

    // Matches Java's case-insensitive literal comparison, so a folded substring test is a safe prefilter.
    static String fold(String s) {
        int n = s.length();
        char[] a = null;
        for (int i = 0; i < n; i++) {
            char c = s.charAt(i);
            char r;
            if (c < 128) r = (c >= 'A' && c <= 'Z') ? (char) (c + 32) : c;
            else r = Character.toLowerCase(Character.toUpperCase(c));
            if (r != c) {
                if (a == null) a = s.toCharArray();
                a[i] = r;
            }
        }
        return a == null ? s : new String(a);
    }

    // ---- CSV ----
    static List<Map<String, String>> readCsv(String path) throws IOException {
        String s = new String(Files.readAllBytes(Paths.get(path)), StandardCharsets.UTF_8);
        s = s.replace("\r\n", "\n").replace('\r', '\n');
        List<List<String>> rows = new ArrayList<>();
        List<String> row = new ArrayList<>();
        StringBuilder f = new StringBuilder();
        boolean q = false, any = false;
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (q) {
                if (c == '"') {
                    if (i + 1 < s.length() && s.charAt(i + 1) == '"') { f.append('"'); i++; } else q = false;
                } else f.append(c);
            } else if (c == '"') { q = true; any = true; }
            else if (c == ',') { row.add(f.toString()); f.setLength(0); any = true; }
            else if (c == '\n') {
                if (any || f.length() > 0) { row.add(f.toString()); rows.add(row); }
                row = new ArrayList<>(); f.setLength(0); any = false;
            } else { f.append(c); any = true; }
        }
        if (any || f.length() > 0) { row.add(f.toString()); rows.add(row); }
        List<Map<String, String>> out = new ArrayList<>();
        List<String> head = rows.get(0);
        for (int r = 1; r < rows.size(); r++) {
            Map<String, String> m = new HashMap<>();
            List<String> rw = rows.get(r);
            for (int i = 0; i < head.size() && i < rw.size(); i++) m.put(head.get(i), rw.get(i));
            out.add(m);
        }
        return out;
    }

    static boolean has(String t, String... subs) {
        for (String x : subs) if (t.indexOf(x) >= 0) return true;
        return false;
    }

    static boolean upperRun6(String s) {
        int n = 0;
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if ((c >= 'A' && c <= 'Z') || c == 'Ä' || c == 'Ö') { if (++n >= 6) return true; } else n = 0;
        }
        return false;
    }

    // Necessary condition of toistuva-sana: the trailing word run of one token starts the next token.
    static boolean repeatedWord(String s) {
        int n = s.length(), i = 0, ps = -1, pe = -1;
        while (i < n) {
            while (i < n && (s.charAt(i) == ' ' || s.charAt(i) == '\t')) i++;
            if (i >= n) break;
            int st = i;
            while (i < n && s.charAt(i) != ' ' && s.charAt(i) != '\t') i++;
            if (ps >= 0) {
                int k = pe;
                while (k > ps) {
                    int cp = s.codePointBefore(k);
                    if (!isPyWord(cp)) break;
                    k -= Character.charCount(cp);
                }
                if (k < pe && s.startsWith(s.substring(k, pe), st)) return true;
            }
            ps = st; pe = i;
        }
        return false;
    }

    static final Map<String, Pre> PRE = new HashMap<>();
    static {
        PRE.put("(?<=\\w)[ \\t]+[-–—][ \\t]+(?=\\w)", (t, f) -> has(t, "-", "–", "—"));
        PRE.put("(?<=\\S)  +(?=\\S)", (t, f) -> t.contains("  "));
        PRE.put("!{2,}", (t, f) -> t.contains("!!"));
        PRE.put("\\b[A-ZÄÖ]{6,}\\b", (t, f) -> upperRun6(t));
        PRE.put("(?<=\\w) \\([^)]*\\)", (t, f) -> t.contains(" ("));
        PRE.put("[ \\t]/[ \\t]", (t, f) -> has(t, " /", "\t/"));
        PRE.put("(?<![\\w./:])(?![A-Z]+/[A-Z]+\\b)[A-Za-zÅÄÖåäö]{3,}/[A-Za-zÅÄÖåäö]{3,}(?![\\w/])", (t, f) -> t.indexOf('/') >= 0);
        PRE.put("\\b\\w+\\(s\\)", (t, f) -> t.contains("(s)"));
        PRE.put("(?i)\\besim\\.", (t, f) -> f.contains("esim."));
        PRE.put("(?i)\\bts\\.", (t, f) -> f.contains("ts."));
        PRE.put("\\b(?:e\\.g\\.|i\\.e\\.)", (t, f) -> has(t, "e.g.", "i.e."));
        PRE.put("\\w[ \\t]+[,.:;](?=\\s|$)", (t, f) -> has(t, " ,", " .", " :", " ;", "\t,", "\t.", "\t:", "\t;"));
        PRE.put("(?<![\\w-])(\\w+)[ \\t]+\\1\\b(?!-)", (t, f) -> repeatedWord(t));
        PRE.put("^#+\\s*\\d+(?:\\.\\d+)*\\.?\\s", (t, f) -> t.startsWith("#"));
        PRE.put("(?<=[a-zåäö]): (?=[a-zåäö])", (t, f) -> t.contains(": "));
        PRE.put("\\bRP\\b", (t, f) -> t.contains("RP"));
        PRE.put("—", (t, f) -> t.contains("—"));
        PRE.put("^#+\\s*(?:Step|Vaihe)\\s+\\d+\\s*[-–—,:]", (t, f) -> t.startsWith("#"));
        PRE.put("\\bBQ\\b", (t, f) -> t.contains("BQ"));
        PRE.put("\\bhtp\\b", (t, f) -> t.contains("htp"));
        PRE.put("\\bGapps (?:OY|oy)\\b", (t, f) -> t.contains("Gapps "));
        PRE.put("\\bMonday CRM\\b", (t, f) -> t.contains("Monday CRM"));
        PRE.put("\\b(?:Business-ID|Business Id|BusinessID)\\b", (t, f) -> t.contains("Business"));
        PRE.put("^{suomi}#+\\s+\\S+(?:\\s+\\S+)*?\\s+-?(?P<osuma>(?!(?:{erisnimet}))(?![A-ZÅÄÖ]{2,}\\b)[A-ZÅÄÖ]\\w*)", (t, f) -> t.startsWith("#"));
    }

    static Rules loadRules(String root) throws IOException {
        Rules R = new Rules();
        Set<String> names = new HashSet<>();
        List<Rule> rules = new ArrayList<>();
        Map<String, String> sev = new HashMap<>();
        sev.put("erisnimi", ""); sev.put("kielletty", "virhe"); sev.put("oikea_muoto", "virhe"); sev.put("vältä", "huomio");
        for (Map<String, String> row : readCsv(root + "/vocabulary/sanasto.csv")) {
            String sg = row.get("suositus");
            for (int i = 0; i < sg.length(); ) {
                int cp = sg.codePointAt(i);
                if (isPyWord(cp) || cp == '&' || cp == '.') {
                    int j = i;
                    while (j < sg.length()) {
                        int c2 = sg.codePointAt(j);
                        if (!(isPyWord(c2) || c2 == '&' || c2 == '.')) break;
                        j += Character.charCount(c2);
                    }
                    if (Character.isUpperCase(sg.codePointAt(i))) names.add(sg.substring(i, j));
                    i = j;
                } else i += Character.charCount(cp);
            }
            if (row.get("tyyppi").equals("erisnimi")) continue;
            Rule r = new Rule();
            r.id = row.get("termi"); r.vocabulary = true; r.message = row.get("selitys");
            r.suggestion = sg; r.severity = sev.get(row.get("tyyppi"));
            rules.add(r);
        }
        List<String> nl = new ArrayList<>(names);
        nl.sort((a, b) -> {
            int x = a.codePointCount(0, a.length()), y = b.codePointCount(0, b.length());
            return x != y ? y - x : a.compareTo(b);
        });
        StringBuilder alt = new StringBuilder();
        for (int i = 0; i < nl.size(); i++) { if (i > 0) alt.append('|'); alt.append(esc(nl.get(i))); }
        for (Map<String, String> row : readCsv(root + "/vocabulary/regex.csv")) {
            String raw = row.get("kuvio");
            String kuvio = raw.replace("{erisnimet}", alt.toString());
            Rule r = new Rule();
            r.id = row.get("id"); r.message = row.get("viesti"); r.suggestion = ""; r.severity = row.get("vakavuus");
            r.hasOsuma = kuvio.contains("(?P<osuma>");
            r.pre = PRE.get(raw);
            r.whole = !CROSSES.matcher(kuvio.replace("{suomi}", FINNISH_HEADING)).find();
            r.src[0] = tr(kuvio.replace("{suomi}", FINNISH_HEADING));
            r.src[1] = tr(kuvio.replace("{suomi}", ""));
            rules.add(r);
        }
        rules.sort((a, b) -> Integer.compare(a.vocabulary ? -a.id.codePointCount(0, a.id.length()) : 0,
                                            b.vocabulary ? -b.id.codePointCount(0, b.id.length()) : 0));
        StringBuilder body = new StringBuilder();
        LinkedHashSet<String> prefixes = new LinkedHashSet<>();
        for (int i = 0; i < rules.size(); i++) {
            Rule r = rules.get(i);
            r.index = i;
            if (r.vocabulary) {
                if (!R.vocab.isEmpty()) body.append('|');
                body.append("(?<v").append(R.vocab.size()).append('>').append(esc(r.id)).append(')');
                R.vocab.add(r);
                String f = fold(r.id);
                prefixes.add(f.length() > 4 ? f.substring(0, 4) : f);
            } else R.regex.add(r);
        }
        R.all = rules;
        R.prefixes = prefixes.toArray(new String[0]);
        if (!R.vocab.isEmpty()) R.vocabSrc = "(?<![" + W + "])(?:" + body + ")";
        return R;
    }

    // ---- text handling ----
    static boolean pySpace(char c) {
        return (c >= 9 && c <= 13) || (c >= 0x1c && c <= 0x20) || c == 0x85 || c == 0xa0 || c == 0x1680
            || (c >= 0x2000 && c <= 0x200a) || c == 0x2028 || c == 0x2029 || c == 0x202f || c == 0x205f || c == 0x3000;
    }

    static String strip(String s) {
        int a = 0, b = s.length();
        while (a < b && pySpace(s.charAt(a))) a++;
        while (b > a && pySpace(s.charAt(b - 1))) b--;
        return s.substring(a, b);
    }

    static List<String> splitLines(String s) {
        List<String> out = new ArrayList<>();
        int start = 0, n = s.length();
        for (int i = 0; i < n; i++) {
            char c = s.charAt(i);
            if (c == '\n' || c == '\r' || c == 0x0b || c == 0x0c || c == 0x1c || c == 0x1d || c == 0x1e || c == 0x85 || c == 0x2028 || c == 0x2029) {
                out.add(s.substring(start, i));
                start = i + 1;
                if (c == '\r' && start < n && s.charAt(start) == '\n') { start++; i++; }
            }
        }
        if (start < n) out.add(s.substring(start));
        return out;
    }

    static String mask(String line) {
        if (line.indexOf('`') < 0 && line.indexOf('<') < 0 && !line.contains("](") && !line.contains("http")) return line;
        Matcher m = MASK.matcher(line);
        if (!m.find()) return line;
        StringBuilder b = new StringBuilder(line.length());
        int last = 0;
        do {
            b.append(line, last, m.start());
            int cps = line.codePointCount(m.start(), m.end());
            for (int k = 0; k < cps; k++) b.append('\0');
            last = m.end();
        } while (m.find());
        b.append(line, last, line.length());
        return b.toString();
    }

    static boolean isFinnish(String text) {
        if (!text.startsWith("---")) return false;
        int end = text.indexOf("\n---", 3);
        return end > 0 && LANG_FI.matcher(text.substring(0, end)).find();
    }

    static int cols(String s, int from, int to) {
        return s.codePointCount(from, to);
    }

    static Finding finding(String name, int line, Rule r, int col, String match, int order) {
        Finding f = new Finding();
        f.file = name; f.line = line; f.column = col; f.severity = r.severity; f.rule = r.id;
        f.match = match; f.message = r.message; f.suggestion = r.suggestion; f.order = order;
        return f;
    }

    static int lineOf(int[] starts, int n, int pos) {
        int lo = 0, hi = n - 1;
        while (lo < hi) {
            int mid = (lo + hi + 1) >>> 1;
            if (starts[mid] <= pos) lo = mid; else hi = mid - 1;
        }
        return lo;
    }

    static List<Finding> check(String name, String text, Rules R) {
        boolean fin = isFinnish(text);
        int fi = fin ? 1 : 0;
        List<String> raw = splitLines(text);
        int cap = raw.size();
        int[] no = new int[cap];
        String[] t = new String[cap];
        String[] f = new String[cap];
        int n = 0;
        boolean inCode = false, inFront = !raw.isEmpty() && strip(raw.get(0)).equals("---");
        for (int i = 0; i < raw.size(); i++) {
            String line = raw.get(i);
            if (inFront) {
                if (i > 0 && strip(line).equals("---")) inFront = false;
                continue;
            }
            int k = 0;
            while (k < line.length() && pySpace(line.charAt(k))) k++;
            if (line.startsWith("```", k) || line.startsWith("~~~", k)) { inCode = !inCode; continue; }
            if (inCode || line.contains(IGNORE) || line.startsWith("|", k)) continue;
            String m = mask(line);
            no[n] = i + 1; t[n] = m; f[n] = fold(m); n++;
        }
        List<Finding> out = new ArrayList<>();
        if (n == 0) return out;

        // Vocabulary: try the regex only where the first four letters of a term occur.
        if (R.vocabSrc != null) {
            Matcher m = null;
            int groups = R.vocab.size();
            int[] hits = new int[16];
            for (int i = 0; i < n; i++) {
                String fl = f[i];
                int nh = 0;
                for (String p : R.prefixes) {
                    int at = fl.indexOf(p);
                    while (at >= 0) {
                        if (nh == hits.length) hits = Arrays.copyOf(hits, nh * 2);
                        hits[nh++] = at;
                        at = fl.indexOf(p, at + 1);
                    }
                }
                if (nh == 0) continue;
                if (nh > 1) Arrays.sort(hits, 0, nh);
                String line = t[i];
                if (m == null) { m = R.vocabPattern().matcher(line); m.useTransparentBounds(true); m.useAnchoringBounds(false); }
                else m.reset(line);
                int end = 0, last = -1;
                for (int h = 0; h < nh; h++) {
                    int at = hits[h];
                    if (at == last || at < end) continue;
                    last = at;
                    m.region(at, line.length());
                    if (m.lookingAt()) {
                        end = m.end();
                        int g = 1;
                        while (g <= groups && m.start(g) < 0) g++;
                        Rule r = R.vocab.get(g - 1);
                        String s = m.group();
                        if (!s.equals(r.suggestion))
                            out.add(finding(name, no[i], r, cols(line, 0, at) + 1, s, -1));
                    }
                }
            }
        }

        // Regex rules
        String allJoined = null;
        int[] allStarts = null;
        int[] cand = new int[n];
        for (Rule r : R.regex) {
            int nc = 0;
            if (r.pre == null) { for (int i = 0; i < n; i++) cand[nc++] = i; }
            else { for (int i = 0; i < n; i++) if (r.pre.test(t[i], f[i])) cand[nc++] = i; }
            if (nc == 0) continue;
            Pattern p = r.get(fi);
            if (!r.whole) {
                for (int c = 0; c < nc; c++) {
                    int li = cand[c];
                    String s = t[li];
                    Matcher m = p.matcher(s);
                    while (m.find()) {
                        if (r.hasOsuma) out.add(finding(name, no[li], r, cols(s, 0, m.start("osuma")) + 1, m.group("osuma"), r.index));
                        else out.add(finding(name, no[li], r, cols(s, 0, m.start()) + 1, m.group(), r.index));
                    }
                }
            } else {
                String joined;
                int[] starts;
                if (nc == n && allJoined != null) { joined = allJoined; starts = allStarts; }
                else {
                    StringBuilder sb = new StringBuilder();
                    starts = new int[nc];
                    for (int i = 0; i < nc; i++) {
                        if (i > 0) sb.append('\n');
                        starts[i] = sb.length();
                        sb.append(t[cand[i]]);
                    }
                    joined = sb.toString();
                    if (nc == n) { allJoined = joined; allStarts = starts; }
                }
                Matcher m = p.matcher(joined);
                while (m.find()) {
                    int k = lineOf(starts, nc, m.start());
                    out.add(finding(name, no[cand[k]], r, cols(joined, starts[k], m.start()) + 1, m.group(), r.index));
                }
            }
        }
        out.sort((a, b) -> {
            if (a.line != b.line) return Integer.compare(a.line, b.line);
            if (a.column != b.column) return Integer.compare(a.column, b.column);
            return Integer.compare(a.order, b.order);
        });
        return out;
    }

    // ---- output ----
    static void jstr(StringBuilder b, String s) {
        b.append('"');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': b.append("\\\""); break;
                case '\\': b.append("\\\\"); break;
                case '\n': b.append("\\n"); break;
                case '\r': b.append("\\r"); break;
                case '\t': b.append("\\t"); break;
                case '\b': b.append("\\b"); break;
                case '\f': b.append("\\f"); break;
                default:
                    if (c < 0x20) b.append(String.format("\\u%04x", (int) c)); else b.append(c);
            }
        }
        b.append('"');
    }

    static String repr(String s) {
        char q = (s.indexOf('\'') >= 0 && s.indexOf('"') < 0) ? '"' : '\'';
        StringBuilder b = new StringBuilder().append(q);
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c == q || c == '\\') b.append('\\').append(c);
            else if (c == '\n') b.append("\\n");
            else if (c == '\r') b.append("\\r");
            else if (c == '\t') b.append("\\t");
            else if (c < 0x20 || c == 0x7f) b.append(String.format("\\x%02x", (int) c));
            else b.append(c);
        }
        return b.append(q).toString();
    }

    static String readText(String path) throws IOException {
        byte[] bytes = path.equals("<stdin>") ? System.in.readAllBytes() : Files.readAllBytes(Paths.get(path));
        String s = new String(bytes, StandardCharsets.UTF_8);
        if (s.indexOf('\r') >= 0) s = s.replace("\r\n", "\n").replace('\r', '\n');
        return s;
    }

    public static void main(String[] args) throws Exception {
        String root = null;
        boolean json = false;
        List<String> files = new ArrayList<>();
        for (int i = 0; i < args.length; i++) {
            if (args[i].equals("--rules")) root = args[++i];
            else if (args[i].equals("--json")) json = true;
            else files.add(args[i]);
        }
        if (root == null) { System.err.println("usage: Check --rules DIR [--json] FILE..."); System.exit(2); }
        if (files.isEmpty()) files.add("<stdin>");
        final Rules R = loadRules(root);
        final String[] fa = files.toArray(new String[0]);
        final List<Finding>[] res = new List[fa.length];
        int th = Math.min(fa.length, Integer.getInteger("check.threads", Runtime.getRuntime().availableProcessors()));
        final AtomicInteger next = new AtomicInteger();
        final Throwable[] err = new Throwable[1];
        Runnable work = () -> {
            try {
                int i;
                while ((i = next.getAndIncrement()) < fa.length) res[i] = check(fa[i], readText(fa[i]), R);
            } catch (Throwable e) { err[0] = e; }
        };
        Thread[] ts = new Thread[th];
        for (int i = 0; i < th; i++) { ts[i] = new Thread(null, work, "w" + i, 512L << 20); ts[i].start(); }
        for (Thread x : ts) x.join();
        if (err[0] != null) { err[0].printStackTrace(); System.exit(2); }

        StringBuilder b = new StringBuilder(1 << 16);
        int exit = 0, count = 0;
        for (List<Finding> l : res) for (Finding x : l) { count++; if (x.severity.equals("virhe")) exit = 1; }
        if (json) {
            if (count == 0) b.append("[]\n");
            else {
                b.append("[\n");
                boolean first = true;
                for (List<Finding> l : res) for (Finding x : l) {
                    if (!first) b.append(",\n");
                    first = false;
                    b.append("  {\n    \"file\": "); jstr(b, x.file);
                    b.append(",\n    \"line\": ").append(x.line);
                    b.append(",\n    \"column\": ").append(x.column);
                    b.append(",\n    \"severity\": "); jstr(b, x.severity);
                    b.append(",\n    \"rule\": "); jstr(b, x.rule);
                    b.append(",\n    \"match\": "); jstr(b, x.match);
                    b.append(",\n    \"message\": "); jstr(b, x.message);
                    b.append(",\n    \"suggestion\": "); jstr(b, x.suggestion);
                    b.append("\n  }");
                }
                b.append("\n]\n");
            }
        } else {
            for (List<Finding> l : res) for (Finding x : l) {
                b.append(x.file).append(':').append(x.line).append(':').append(x.column).append("  ").append(x.severity)
                 .append("  ").append(repr(x.match)).append(": ").append(x.message);
                if (!x.suggestion.isEmpty()) b.append("  → ").append(x.suggestion);
                b.append('\n');
            }
        }
        OutputStream o = new BufferedOutputStream(new FileOutputStream(FileDescriptor.out), 1 << 16);
        o.write(b.toString().getBytes(StandardCharsets.UTF_8));
        o.flush();
        System.exit(exit);
    }
}
