#!/usr/bin/env python3
"""
JOVQO IME Dictionary & Stroke Dataset Builder
Brand: JOVQO | Author: JOVQO
Compiles authentic open-source Chinese dictionaries (Rime / libime / wamerican)
into compact, fast-loading gzipped tables embedded inside JOVQO-IME.
"""

import gzip
import json
import math
import os
import re
from collections import defaultdict

OUT_DIR = "/home/antigravity/jovqo-ime/internal/data/assets"
os.makedirs(OUT_DIR, exist_ok=True)


def is_cjk_char(ch: str) -> bool:
    cp = ord(ch)
    return (0x4E00 <= cp <= 0x9FFF) or (0x3400 <= cp <= 0x4DBF)


def is_pure_cjk(s: str) -> bool:
    return bool(s) and all(is_cjk_char(c) for c in s)


def build_pinyin_and_bigrams():
    # 1. Load pinyin_simp.dict.yaml (AOSP Simplified Chinese with integer weights)
    entries = {}  # (word, py_joined) -> weight
    char_freq = defaultdict(int)

    in_data = False
    with open("/usr/share/rime-data/pinyin_simp.dict.yaml", "r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not in_data:
                if line == "...":
                    in_data = True
                continue
            if not line or line.startswith("#"):
                continue
            parts = line.split("\t")
            if len(parts) < 2:
                continue
            word = parts[0].strip()
            py = " ".join(parts[1].strip().lower().split())
            if not word or not py or not re.match(r"^[a-z ]+$", py):
                continue
            weight = 10
            if len(parts) >= 3:
                try:
                    weight = max(1, int(float(parts[2])))
                except ValueError:
                    weight = 10
            key = (word, py)
            if weight > entries.get(key, 0):
                entries[key] = weight
            if len(word) == 1 and is_cjk_char(word):
                char_freq[word] = max(char_freq[word], weight)

    # 2. Enrich with libime sc.dict (209k Simplified Chinese entries with log10 probs)
    if os.path.exists("/tmp/libime_sc.txt"):
        with open("/tmp/libime_sc.txt", "r", encoding="utf-8") as f:
            for line in f:
                parts = line.strip().split()
                if len(parts) < 3:
                    continue
                word = parts[0]
                py_raw = parts[1].replace("'", " ").lower()
                if not is_pure_cjk(word) or len(word) > 8:
                    continue
                if not re.match(r"^[a-z ]+$", py_raw):
                    continue
                try:
                    logp = float(parts[2])
                except ValueError:
                    continue
                # Convert libime log10 probability to bounded frequency score (5..25000)
                if logp == 0.0:
                    w = 5
                else:
                    # Typical logp ranges from -1.5 (very common) to -8.0 (rare)
                    norm = max(0.0, min(1.0, (logp + 8.5) / 7.5))
                    w = max(5, int((norm ** 3) * 25000))
                key = (word, py_raw)
                # Preserve calibrated pinyin_simp frequencies for existing entries
                if key not in entries:
                    if len(word) == 1 or w >= 40:
                        entries[key] = w
                elif len(word) > 1:
                    entries[key] = max(entries[key], w)
                if len(word) == 1:
                    char_freq[word] = max(char_freq[word], entries.get(key, w))

    # 3. Curated modern high-frequency & JOVQO brand entries
    curated = [
        ("输入法", "shu ru fa", 85000),
        ("中文输入法", "zhong wen shu ru fa", 75000),
        ("界面", "ye tai bo li", 65000),
        ("深松绿", "shen song lv", 65000),
        ("深松绿", "shen song lu", 55000),
        ("黑金", "hei jin", 50000),
        ("流金", "liu jin", 50000),
        ("香槟金", "xiang bin jin", 45000),
        ("双拼", "shuang pin", 65000),
        ("小鹤双拼", "xiao he shuang pin", 55000),
        ("自然码", "zi ran ma", 50000),
        ("微软双拼", "wei ruan shuang pin", 50000),
        ("五笔", "wu bi", 65000),
        ("拼音", "pin yin", 85000),
        ("模糊音", "mo hu yin", 55000),
        ("智能联想", "zhi neng lian xiang", 60000),
        ("云词库", "yun ci ku", 60000),
        ("词库同步", "ci ku tong bu", 60000),
        ("隐私模式", "yin si mo shi", 65000),
        ("零遥测", "ling yao ce", 65000),
        ("语音输入", "yu yin shu ru", 65000),
        ("手写输入", "shou xie shu ru", 65000),
        ("表情符号", "biao qing fu hao", 65000),
        ("剪贴板", "jian tie ban", 75000),
        ("快捷短语", "kuai jie duan yu", 65000),
        ("中英混输", "zhong ying hun shu", 65000),
        ("人工智能", "ren gong zhi neng", 95000),
        ("大模型", "da mo xing", 85000),
        ("云计算", "yun ji suan", 70000),
        ("深度学习", "shen du xue xi", 70000),
        ("开源", "kai yuan", 75000),
        ("代码", "dai ma", 95000),
        ("程序员", "cheng xu yuan", 85000),
        ("数据库", "shu ju ku", 80000),
        ("前端", "qian duan", 80000),
        ("后端", "hou duan", 80000),
        ("架构师", "jia gou shi", 70000),
        ("笔记本电脑", "bi ji ben dian nao", 70000),
        ("智能手机", "zhi neng shou ji", 70000),
        ("微信", "wei xin", 110000),
        ("支付宝", "zhi fu bao", 95000),
        ("抖音", "dou yin", 90000),
        ("小红书", "xiao hong shu", 85000),
        ("哔哩哔哩", "bi li bi li", 75000),
        ("新能源汽车", "xin neng yuan qi che", 75000),
        ("高质量发展", "gao zhi liang fa zhan", 75000),
        ("没问题", "mei wen ti", 120000),
        ("好的", "hao de", 150000),
        ("谢谢", "xie xie", 150000),
        ("你好", "ni hao", 160000),
        ("你好世界", "ni hao shi jie", 70000),
        ("早上好", "zao shang hao", 90000),
        ("晚上好", "wan shang hao", 90000),
        ("今天天气真好", "jin tian tian qi zhen hao", 75000),
        ("我想去北京", "wo xiang qu bei jing", 70000),
        ("中国人", "zhong guo ren", 95000),
        ("中国人民", "zhong guo ren min", 95000),
        ("西安", "xi an", 120000),
        ("绿色", "lv se", 90000),
        ("旅行", "lv xing", 85000),
        ("律师", "lv shi", 80000),
        ("女生", "nv sheng", 95000),
        ("女人", "nv ren", 90000),
        ("电脑", "dian nao", 110000),
        ("手机", "shou ji", 120000),
        ("开心", "kai xin", 110000),
        ("加油", "jia you", 100000),
        ("恭喜发财", "gong xi fa cai", 80000),
        ("工作顺利", "gong zuo shun li", 80000),
        ("身体健康", "shen ti jian kang", 80000),
        ("万事如意", "wan shi ru yi", 80000),
        ("JOVQO", "k zong", 90000),
        ("JOVQO", "jovqo", 95000),
    ]
    for w, py, wt in curated:
        entries[(w, py)] = max(entries.get((w, py), 0), wt)
        if len(w) == 1 and is_cjk_char(w):
            char_freq[w] = max(char_freq[w], wt)

    # Sort & cap: keep all single chars (with weight > 0) + top 60,000 multi-char phrases
    singles = [(w, py, wt) for (w, py), wt in entries.items() if len(w) == 1]
    phrases = [(w, py, wt) for (w, py), wt in entries.items() if len(w) > 1]
    singles.sort(key=lambda x: (-x[2], x[1], x[0]))
    phrases.sort(key=lambda x: (-x[2], x[1], x[0]))

    # Keep top 12,000 single char readings + top 58,000 phrases = 70,000 high-quality entries
    kept = singles[:12000] + phrases[:58000]

    with gzip.open(os.path.join(OUT_DIR, "pinyin.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for w, py, wt in kept:
            out.write(f"{w}\t{py}\t{wt}\n")

    print(f"[pinyin] wrote {len(kept)} entries ({len(singles[:12000])} singles, {len(phrases[:58000])} phrases)")

    # 4. Build Bigram / Association table from phrases + curated everyday associations
    assoc = defaultdict(lambda: defaultdict(int))

    # Extract 1->1, 2->1, 2->2 continuations from top phrases
    for w, _py, wt in phrases[:45000]:
        if not is_pure_cjk(w):
            continue
        if len(w) == 2:
            assoc[w[0]][w[1]] += wt
        elif len(w) == 3:
            assoc[w[:2]][w[2]] += wt
            assoc[w[0]][w[1:]] += wt // 2
        elif len(w) == 4:
            assoc[w[:2]][w[2:]] += wt
            assoc[w[:3]][w[3]] += wt

    curated_assoc = {
        "你好": [("世界", 50000), ("吗", 48000), ("呀", 45000), ("朋友", 40000), ("欢迎", 38000), ("请问", 36000)],
        "今天": [("天气", 60000), ("晚上", 55000), ("下午", 52000), ("上午", 48000), ("星期", 45000), ("开心", 40000)],
        "天气": [("真好", 60000), ("预报", 55000), ("不错", 50000), ("晴朗", 45000), ("很冷", 40000), ("很热", 38000)],
        "中国": [("人民", 70000), ("北京", 60000), ("经济", 55000), ("文化", 52000), ("发展", 50000), ("特色", 48000), ("人", 46000)],
        "人工": [("智能", 90000), ("成本", 40000), ("服务", 38000), ("操作", 35000)],
        "智能": [("输入法", 60000), ("手机", 55000), ("联想", 52000), ("家居", 48000), ("驾驶", 45000), ("助手", 42000)],
        "输入": [("法", 90000), ("框", 55000), ("密码", 50000), ("内容", 48000), ("设备", 42000)],
        "隐私": [("模式", 80000), ("保护", 65000), ("安全", 60000), ("政策", 45000)],
        "液态": [("玻璃", 85000), ("金属", 50000), ("硅胶", 45000)],
        "工作": [("顺利", 70000), ("效率", 60000), ("时间", 55000), ("安排", 50000), ("报告", 45000)],
        "谢谢": [("大家", 65000), ("你", 60000), ("支持", 55000), ("老板", 50000), ("合作", 45000)],
        "非常": [("感谢", 80000), ("不错", 65000), ("好用", 60000), ("漂亮", 55000), ("重要", 50000)],
        "JOVQO": [("输入法", 90000), ("中文输入法", 85000), ("主题", 50000), ("隐私模式", 48000)],
        "JOVQO": [("出品", 80000), ("设计", 75000), ("你好", 60000), ("牛", 55000)],
        "我": [("想", 80000), ("是", 78000), ("们", 75000), ("在", 70000), ("的", 68000), ("要", 65000), ("会", 60000)],
        "你": [("好", 90000), ("是", 75000), ("们", 72000), ("的", 68000), ("在", 65000), ("看", 60000)],
        "大家": [("好", 85000), ("一起", 60000), ("都", 55000), ("辛苦了", 50000)],
        "软件": [("开发", 70000), ("工程", 65000), ("测试", 60000), ("系统", 55000)],
        "系统": [("设置", 70000), ("架构", 65000), ("更新", 60000), ("安全", 55000)],
        "设计": [("风格", 70000), ("方案", 65000), ("师", 60000), ("理念", 55000)],
    }
    for prefix, nexts in curated_assoc.items():
        for nxt, wt in nexts:
            assoc[prefix][nxt] = max(assoc[prefix][nxt], wt)

    # Keep top 8 continuations per prefix for up to 14,000 most active prefixes
    scored_prefixes = []
    for p, nxt_map in assoc.items():
        top_next = sorted(nxt_map.items(), key=lambda x: -x[1])[:8]
        total_w = sum(v for _, v in top_next)
        scored_prefixes.append((total_w, p, top_next))
    scored_prefixes.sort(key=lambda x: -x[0])

    with gzip.open(os.path.join(OUT_DIR, "bigrams.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for _, p, top_next in scored_prefixes[:14000]:
            items = ",".join(f"{w}:{wt}" for w, wt in top_next)
            out.write(f"{p}\t{items}\n")

    print(f"[bigrams] wrote {min(len(scored_prefixes), 14000)} association prefixes")
    return char_freq


def build_wubi86():
    rows = []
    in_data = False
    seen = set()
    with open("/usr/share/rime-data/wubi86.dict.yaml", "r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not in_data:
                if line == "...":
                    in_data = True
                continue
            if not line or line.startswith("#"):
                continue
            parts = line.split("\t")
            if len(parts) < 2:
                continue
            word = parts[0].strip()
            code = parts[1].strip().lower()
            if not word or not code or not re.match(r"^[a-y]{1,4}$", code):
                continue
            if not is_pure_cjk(word):
                continue
            wt = 100
            if len(parts) >= 3:
                try:
                    wt = max(1, int(float(parts[2])))
                except ValueError:
                    wt = 100
            key = (code, word)
            if key in seen:
                continue
            seen.add(key)
            rows.append((code, word, wt))

    # Keep all 1-2 code entries + all single chars + top phrases up to 55,000
    priority = [r for r in rows if len(r[0]) <= 2 or len(r[1]) == 1]
    others = [r for r in rows if len(r[0]) > 2 and len(r[1]) > 1]
    others.sort(key=lambda x: -x[2])
    kept = priority + others[:max(0, 55000 - len(priority))]
    kept.sort(key=lambda x: (x[0], -x[2]))

    with gzip.open(os.path.join(OUT_DIR, "wubi86.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for code, word, wt in kept:
            out.write(f"{code}\t{word}\t{wt}\n")
    print(f"[wubi86] wrote {len(kept)} entries")


def build_wubi98(char_freq):
    rows = []
    in_data = False
    seen = set()
    order_rank = defaultdict(int)
    with open("/tmp/wubi98.txt", "r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not in_data:
                if line == "[Data]":
                    in_data = True
                continue
            if not line or line.startswith("#"):
                continue
            parts = line.split()
            if len(parts) < 2:
                continue
            code = parts[0].lower()
            word = parts[1]
            if not re.match(r"^[a-y]{1,4}$", code) or not is_pure_cjk(word):
                continue
            key = (code, word)
            if key in seen:
                continue
            seen.add(key)
            order_rank[code] += 1
            # Higher weight for earlier entries under the same code + character frequency boost
            base_wt = max(10, 10000 - order_rank[code] * 80)
            if len(word) == 1:
                base_wt += min(50000, char_freq.get(word, 0))
            rows.append((code, word, base_wt))

    priority = [r for r in rows if len(r[0]) <= 2 or len(r[1]) == 1]
    others = [r for r in rows if len(r[0]) > 2 and len(r[1]) > 1]
    others.sort(key=lambda x: -x[2])
    kept = priority + others[:max(0, 52000 - len(priority))]
    kept.sort(key=lambda x: (x[0], -x[2]))

    with gzip.open(os.path.join(OUT_DIR, "wubi98.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for code, word, wt in kept:
            out.write(f"{code}\t{word}\t{wt}\n")
    print(f"[wubi98] wrote {len(kept)} entries")


def build_strokes(char_freq):
    # Extract stroke orders (h/s/p/n/z) from Rime stroke.dict.yaml, prioritizing common Simplified Hanzi
    stroke_map = {}
    in_data = False
    with open("/usr/share/rime-data/stroke.dict.yaml", "r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not in_data:
                if line == "...":
                    in_data = True
                continue
            if not line or line.startswith("#"):
                continue
            parts = line.split("\t")
            if len(parts) < 2:
                continue
            ch = parts[0].strip()
            seq = parts[1].strip().lower()
            if len(ch) != 1 or not is_cjk_char(ch) or not re.match(r"^[hspnz]+$", seq):
                continue
            if ch not in stroke_map:
                stroke_map[ch] = seq

    # Sort by known Simplified Chinese frequency so common characters always win tie-breaks
    items = []
    for ch, seq in stroke_map.items():
        freq = char_freq.get(ch, 0)
        if freq > 0:
            items.append((ch, seq, freq))
    items.sort(key=lambda x: (-x[2], len(x[1]), x[0]))
    kept = items[:10000]

    with gzip.open(os.path.join(OUT_DIR, "strokes.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for ch, seq, freq in kept:
            out.write(f"{ch}\t{seq}\t{freq}\n")
    print(f"[strokes] wrote {len(kept)} common Hanzi stroke templates")


def build_english():
    words = {}
    # High-priority tech / everyday / brand vocabulary
    boost = {
        "JOVQO": 99999, "Windows": 90000, "GitHub": 88000, "VSCode": 86000,
        "Python": 88000, "Golang": 82000, "TypeScript": 82000, "JavaScript": 82000,
        "Docker": 80000, "Linux": 82000, "macOS": 80000, "Android": 80000,
        "iPhone": 85000, "iPad": 80000, "MacBook": 80000, "WeChat": 84000,
        "API": 88000, "JSON": 85000, "HTML": 84000, "CSS": 84000, "SQL": 84000,
        "HTTP": 82000, "HTTPS": 82000, "WebDAV": 78000, "Whisper": 78000,
        "AI": 95000, "LLM": 85000, "GPT": 85000, "PDF": 86000, "Excel": 85000,
        "Word": 84000, "PowerPoint": 80000, "Chrome": 85000, "Edge": 84000,
        "WiFi": 86000, "CPU": 84000, "GPU": 86000, "RAM": 80000, "SSD": 80000,
        "OK": 95000, "Hello": 90000, "World": 85000, "Email": 85000, "Code": 88000,
        "App": 88000, "Pro": 82000, "Max": 82000, "UI": 85000, "UX": 82000,
        "Git": 86000, "React": 82000, "Vue": 80000, "Node": 82000, "Rust": 82000,
        "Java": 84000, "OpenAI": 82000, "Google": 88000, "Microsoft": 86000,
        "Apple": 88000, "Tesla": 82000, "Nvidia": 84000, "AMD": 80000, "Intel": 80000,
        "design": 70000, "project": 72000, "system": 72000, "server": 70000,
        "client": 70000, "config": 70000, "debug": 70000, "build": 70000,
        "test": 72000, "deploy": 68000, "cloud": 72000, "privacy": 70000,
        "glass": 68000, "liquid": 68000, "gold": 70000, "green": 70000,
        "hello": 85000, "world": 80000, "thanks": 78000, "please": 75000,
        "sorry": 75000, "good": 80000, "nice": 78000, "great": 78000,
        "work": 75000, "time": 75000, "today": 75000, "happy": 75000,
        "love": 78000, "music": 72000, "video": 74000, "photo": 72000,
        "file": 74000, "folder": 70000, "sync": 72000, "voice": 72000,
        "emoji": 74000, "input": 72000, "keyboard": 70000, "theme": 72000,
    }
    for w, wt in boost.items():
        words[w.lower()] = (w, wt)

    if os.path.exists("/usr/share/dict/american-english"):
        with open("/usr/share/dict/american-english", "r", encoding="utf-8", errors="ignore") as f:
            for line in f:
                w = line.strip()
                if not re.match(r"^[a-zA-Z]{2,16}$", w):
                    continue
                if w[0].isupper() and w.lower() not in words:
                    continue  # skip obscure proper nouns unless curated
                lw = w.lower()
                if lw not in words:
                    # Shorter everyday words slightly preferred
                    wt = max(100, 6000 - len(lw) * 350)
                    words[lw] = (lw, wt)

    items = sorted(words.values(), key=lambda x: (-x[1], x[0]))[:14000]
    with gzip.open(os.path.join(OUT_DIR, "english.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for w, wt in items:
            out.write(f"{w}\t{wt}\n")
    print(f"[english] wrote {len(items)} words")


def build_emoji():
    mapping = defaultdict(list)

    # Curated Simplified Chinese + Pinyin emoji mappings
    curated = {
        "开心": ["😄", "😊", "🥳", "😁"],
        "笑": ["😂", "🤣", "😄", "😊"],
        "大笑": ["🤣", "😂", "😆"],
        "微笑": ["🙂", "😊", "😌"],
        "哈哈": ["😂", "🤣", "😆"],
        "哭": ["😭", "😢", "🥹"],
        "难过": ["😔", "😢", "😞"],
        "生气": ["😠", "😡", "🤬"],
        "害羞": ["😳", "😊", "🙈"],
        "震惊": ["😱", "🤯", "😲"],
        "思考": ["🤔", "🧐", "💭"],
        "酷": ["😎", "🕶️", "✨"],
        "爱心": ["❤️", "💚", "💛", "💖"],
        "喜欢": ["❤️", "😍", "🥰", "💕"],
        "爱": ["❤️", "🥰", "😘", "💘"],
        "点赞": ["👍", "🔥", "👏", "💯"],
        "赞": ["👍", "👏", "🌟"],
        "好": ["👍", "👌", "✨"],
        "加油": ["💪", "🔥", "🚀", "⚡"],
        "庆祝": ["🎉", "🥳", "🎊", "🥂"],
        "恭喜": ["🎉", "🧧", "🎊", "👏"],
        "红包": ["🧧", "💰", "🎉"],
        "钱": ["💰", "💵", "💎", "🪙"],
        "火": ["🔥", "💥", "⚡"],
        "牛": ["🐮", "🔥", "👍", "💯"],
        "鼓掌": ["👏", "🎉", "🙌"],
        "握手": ["🤝", "👏", "💪"],
        "祈祷": ["🙏", "✨", "🌟"],
        "谢谢": ["🙏", "❤️", "😊", "🌹"],
        "再见": ["👋", "😊", "✨"],
        "你好": ["👋", "😊", "✨"],
        "早安": ["🌅", "☀️", "☕", "😊"],
        "晚安": ["🌙", "⭐", "😴", "💤"],
        "咖啡": ["☕", "🧋", "✨"],
        "奶茶": ["🧋", "🥤", "😋"],
        "干杯": ["🥂", "🍻", "🎉"],
        "蛋糕": ["🎂", "🍰", "🥳"],
        "猫": ["🐱", "😺", "🐾"],
        "狗": ["🐶", "🐕", "🐾"],
        "松树": ["🌲", "🌿", "✨"],
        "绿色": ["💚", "🌲", "🌿", "🍀"],
        "金色": ["💛", "✨", "👑", "🏆"],
        "皇冠": ["👑", "✨", "🏆"],
        "钻石": ["💎", "✨", "👑"],
        "星星": ["⭐", "✨", "🌟", "💫"],
        "太阳": ["☀️", "🌞", "🌅"],
        "月亮": ["🌙", "🌕", "✨"],
        "雨": ["🌧️", "☔", "⛈️"],
        "雪": ["❄️", "☃️", "🌨️"],
        "花": ["🌹", "🌸", "🌺", "🌻"],
        "电脑": ["💻", "🖥️", "⌨️"],
        "手机": ["📱", "📲", "💬"],
        "音乐": ["🎵", "🎶", "🎧"],
        "游戏": ["🎮", "🕹️", "🏆"],
        "火箭": ["🚀", "🔥", "✨"],
        "隐私": ["🛡️", "🔒", "🔐"],
        "安全": ["🛡️", "🔒", "✅"],
        "锁": ["🔒", "🔐", "🗝️"],
        "盾牌": ["🛡️", "🔒", "✨"],
        "语音": ["🎙️", "🗣️", "🔊"],
        "手写": ["✍️", "🖌️", "📝"],
        "剪贴板": ["📋", "📎", "📝"],
        "完成": ["✅", "🎉", "💯"],
        "对": ["✅", "✔️", "👍"],
        "错": ["❌", "🚫", "❗"],
        "警告": ["⚠️", "🚨", "❗"],
        "灵感": ["💡", "✨", "🧠"],
        "时间": ["⏰", "⌚", "📅"],
        "飞机": ["✈️", "🛫", "🌍"],
        "汽车": ["🚗", "🚙", "⚡"],
        "书": ["📚", "📖", "📝"],
        "奖杯": ["🏆", "🥇", "👑"],
        "ok": ["👌", "✅", "👍"],
        "666": ["🔥", "👍", "💯", "🎉"],
    }
    for k, ems in curated.items():
        for e in ems:
            if e not in mapping[k]:
                mapping[k].append(e)

    # Supplement from Rime opencc/emoji_word.txt
    emoji_file = "/usr/share/rime-data/opencc/emoji_word.txt"
    if os.path.exists(emoji_file):
        with open(emoji_file, "r", encoding="utf-8") as f:
            for line in f:
                parts = line.strip().split("\t")
                if len(parts) < 2:
                    continue
                word = parts[0].strip()
                vals = parts[1].strip().split()
                if len(vals) < 2:
                    continue
                for e in vals[1:5]:
                    if e not in mapping[word] and len(mapping[word]) < 6:
                        mapping[word].append(e)

    with gzip.open(os.path.join(OUT_DIR, "emoji.tsv.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        for word, ems in sorted(mapping.items()):
            out.write(f"{word}\t{' '.join(ems)}\n")
    print(f"[emoji] wrote {len(mapping)} keyword->emoji mappings")


def build_cloud_packs():
    packs = {
        "tech": {
            "name": "编程开发与AI词库",
            "description": "前沿人工智能、软件工程、云计算与系统开发词汇",
            "entries": [
                ["大语言模型", "da yu yan mo xing", 92000],
                ["多模态", "duo mo tai", 88000],
                ["智能体", "zhi neng ti", 90000],
                ["提示词", "ti shi ci", 88000],
                ["向量数据库", "xiang liang shu ju ku", 84000],
                ["微调", "wei tiao", 82000],
                ["推理加速", "tui li jia su", 80000],
                ["端侧部署", "duan ce bu shu", 80000],
                ["容器化", "rong qi hua", 82000],
                ["微服务", "wei fu wu", 85000],
                ["分布式系统", "fen bu shi xi tong", 84000],
                ["高并发", "gao bing fa", 86000],
                ["零信任", "ling xin ren", 82000],
                ["端到端加密", "duan dao duan jia mi", 84000],
                ["静态类型", "jing tai lei xing", 78000],
                ["内存安全", "nei cun an quan", 80000],
                ["热重载", "re chong zai", 78000],
                ["持续集成", "chi xu ji cheng", 80000],
                ["单元测试", "dan yuan ce shi", 84000],
                ["端到端测试", "duan dao duan ce shi", 80000],
                ["代码审查", "dai ma shen cha", 82000],
                ["性能优化", "xing neng you hua", 86000],
                ["低延迟", "di yan chi", 84000],
                ["界面", "ye tai bo li", 90000],
                ["毛玻璃效果", "mao bo li xiao guo", 84000],
                ["响应式布局", "xiang ying shi bu ju", 82000],
            ],
        },
        "internet": {
            "name": "当代网络热词库",
            "description": "高频日常社交、创意表达与流行新词",
            "entries": [
                ["遥遥领先", "yao yao ling xian", 88000],
                ["松弛感", "song chi gan", 86000],
                ["情绪价值", "qing xu jia zhi", 88000],
                ["硬控", "ying kong", 82000],
                ["含金量", "han jin liang", 86000],
                ["拉满", "la man", 85000],
                ["天花板", "tian hua ban", 86000],
                ["破防", "po fang", 82000],
                ["丝滑", "si hua", 86000],
                ["质感拉满", "zhi gan la man", 84000],
                ["高级感", "gao ji gan", 86000],
                ["氛围感", "fen wei gan", 86000],
                ["神仙颜值", "shen xian yan zhi", 80000],
                ["一整个爱住", "yi zheng ge ai zhu", 78000],
                ["效率神器", "xiao lv shen qi", 84000],
                ["YYDS", "yyds", 82000],
                ["绝绝子", "jue jue zi", 78000],
                ["真香", "zhen xiang", 85000],
                ["干饭", "gan fan", 82000],
                ["摸鱼", "mo yu", 84000],
                ["卷王", "juan wang", 80000],
            ],
        },
        "idiom": {
            "name": "成语与诗词雅集",
            "description": "高频成语、典故与经典名句",
            "entries": [
                ["匠心独运", "jiang xin du yun", 84000],
                ["行云流水", "xing yun liu shui", 86000],
                ["炉火纯青", "lu huo chun qing", 82000],
                ["厚积薄发", "hou ji bo fa", 84000],
                ["精益求精", "jing yi qiu jing", 86000],
                ["运筹帷幄", "yun chou wei wo", 82000],
                ["事半功倍", "shi ban gong bei", 85000],
                ["游刃有余", "you ren you yu", 84000],
                ["一气呵成", "yi qi he cheng", 84000],
                ["曲径通幽", "qu jing tong you", 80000],
                ["松柏长青", "song bai chang qing", 82000],
                ["金玉满堂", "jin yu man tang", 82000],
                ["清风明月", "qing feng ming yue", 80000],
                ["山高水长", "shan gao shui chang", 80000],
                ["宁静致远", "ning jing zhi yuan", 84000],
                ["笃行致远", "du xing zhi yuan", 82000],
                ["守正创新", "shou zheng chuang xin", 84000],
            ],
        },
        "finance": {
            "name": "金融财经与商业词库",
            "description": "投资分析、宏观经济、财税与企业管理术语",
            "entries": [
                ["现金流", "xian jin liu", 86000],
                ["资产配置", "zi chan pei zhi", 84000],
                ["复利效应", "fu li xiao ying", 82000],
                ["风险敞口", "feng xian chang kou", 80000],
                ["供应链", "gong ying lian", 86000],
                ["毛利率", "mao li lv", 84000],
                ["净利润", "jing li run", 86000],
                ["估值模型", "gu zhi mo xing", 80000],
                ["量化交易", "liang hua jiao yi", 82000],
                ["私募基金", "si mu ji jin", 82000],
                ["股权激励", "gu quan ji li", 82000],
                ["财务报表", "cai wu bao biao", 84000],
                ["品牌溢价", "pin pai yi jia", 82000],
                ["核心竞争力", "he xin jing zheng li", 86000],
            ],
        },
        "medical": {
            "name": "医学健康词库",
            "description": "日常诊疗、营养健康与临床常用词汇",
            "entries": [
                ["心血管", "xin xue guan", 84000],
                ["免疫力", "mian yi li", 86000],
                ["新陈代谢", "xin chen dai xie", 84000],
                ["亚健康", "ya jian kang", 82000],
                ["常规体检", "chang gui ti jian", 82000],
                ["核磁共振", "he ci gong zhen", 80000],
                ["抗炎饮食", "kang yan yin shi", 78000],
                ["生物钟", "sheng wu zhong", 82000],
                ["深度睡眠", "shen du shui mian", 84000],
                ["视疲劳", "shi pi lao", 80000],
            ],
        },
    }
    with gzip.open(os.path.join(OUT_DIR, "cloud_packs.json.gz"), "wt", encoding="utf-8", compresslevel=9) as out:
        json.dump(packs, out, ensure_ascii=False)
    print(f"[cloud_packs] wrote {len(packs)} domain packs")


if __name__ == "__main__":
    char_freq = build_pinyin_and_bigrams()
    build_wubi86()
    build_wubi98(char_freq)
    build_strokes(char_freq)
    build_english()
    build_emoji()
    build_cloud_packs()
    print("All JOVQO dictionary assets compiled successfully!")
