"""Compile original authoring rows into public inputs and separate evidence labels."""
from collections import Counter
from hashlib import sha256
import json
from pathlib import Path
import random

ROOT = Path(__file__).resolve().parent
LIMITS = {"tradeoff": {"en": 570, "zh": 680}, "all_fit": {"en": 850, "zh": 850},
          "too_small": {"en": 175, "zh": 175}, "insufficient": {"en": 850, "zh": 850}}
EN = [
    ("Cabinet labels", "The cabinet labels use the same typeface as the directory. The two cabinet diagrams show drawer handles and ventilation slits. Revised drawings are put in a protective folder. A pale border identifies the landscape layout. The archive copy has a small printer's mark at bottom left. Keep the blank index slips under the tray rather than inside the folder."),
    ("Counter layout", "The counter layout diagram identifies the shelf, the partition, the lamp and the folding divider. The wood grain in the drawing is decorative. Retain the diagram with its fold along the dotted guide. The box shown at the lower right is the diagram storage box. The remaining plates document the shape of the holder and the position of its hinges."),
    ("Index and pagination", "The index uses filled squares for paragraphs and hollow squares for tables. Blank pages are deliberate at section breaks. The publisher's address appears on the title page. Display copies may be retained behind the reading stand in a cloth wrapper. Some older pages use a dotted rather than continuous border. Geometric marks in those borders are printer alignment guides."),
    ("Storage archive", "The cover of the archive folder has a strip intended for an inventory code. The historical drawing uses a vertical date grid. The grid is printed beside a sketch of the room, which includes the notice board and a drawing of the folding table. The archive catalogue separates drawings from photographs and maps. A later binding includes an extra paper guard near the centre."),
    ("Figure credits", "The illustrations show specimen shapes and display stands. Black triangles denote printer alignment points. A shaded rectangle shows the location of the page number. Transparent overlays used for the illustration are kept in the illustration pouch. The captions are displayed in two columns. A blank well in a diagram indicates that a part of the drawing is out of view."),
]
ZH = [
    ("柜图标签", "柜图沿用目录页的字体。两张剖面图只绘出抽屉把手和通气孔。修订的纸图收入护页，横图边缘使用浅边框。档案留存联左下方有印厂的小记号。空白索引纸放在托盘下，不装进图夹。柜顶的几根线条属于画面参照。"),
    ("柜台布局", "柜台图中画出托架、挡板、照明灯和折叠隔扇。图上的木纹是制图装饰。保留图纸时沿虚线折叠。右下角的盒子是装图用的盒子。其他图版记录支架造型及合页所在处。边角留白便于装订，插图不带比例。"),
    ("索引页码", "索引使用实心方块标段落，用空心方块标表格。章节之间留白是排版安排。印制单位的地址印在扉页。展示副本可套布袋放在阅读架后。旧版有些地方用点线代替单线。页边的几何符号是印刷对位记号。"),
    ("档夹布置", "留档封皮有一条填写盘点编号的窄带。旧纸图使用纵向日期格，画在房间示意图旁边。房间示意图还画了公告板与折叠桌。档案目录把绘图、照片和地图分开。后期装订在中间额外加了一层护纸。"),
    ("图版说明", "插图绘出几种样件轮廓与配套展台。黑三角用于印刷定位，灰色长方形表示页码所在位置。插图的透明叠片收入图版袋中。图注分成两栏，缺口只表示这一角不在画面之内。留白区也用来防止装订遮盖图形。"),
]


def digest(data):
    return sha256(data).hexdigest()


def anchor(doc):
    raw = doc["body"].encode()
    return dict(document=doc["key"], start=0, end=len(raw), sha256=digest(raw))


def compile_rows():
    questions, documents, gold, alternatives = [], [], {}, {}
    counts = Counter()
    for line in (ROOT/"cases.tsv").read_text(encoding="utf8").splitlines():
        if not line or line.startswith("#"):
            continue
        lang, family, bucket, scenario, topic, query, first, second, alternate = line.split("|")
        counts[lang] += 1
        qid = f"trade-{lang}-{counts[lang]:02d}"
        project = qid
        scope = dict(version=1, mode="compare", editions=["spring", "autumn"]) if scenario == "compare" else dict(version=1, mode="current")
        def doc(suffix, title, text, edition="autumn"):
            return dict(key=f"{qid}-{suffix}", title=f"{topic} · {title}", body=text, family=family,
                        edition=edition, current=edition=="autumn", project=project, language=lang)
        a = doc("a", "Circular 3" if lang=="en" else "通告三", first, "spring" if scenario=="compare" else "autumn")
        b = doc("b", "Desk copy" if lang=="en" else "柜台本", second)
        extras = [doc(str(i), title, f"{topic}。{body}" if lang=="zh" else f"{topic}. {body}",
                      "spring" if scenario=="compare" and i%2 else "autumn")
                  for i,(title,body) in enumerate(EN if lang=="en" else ZH)] if bucket=="tradeoff" else []
        alias = doc("x","Public copy" if lang=="en" else "公开副本",alternate) if alternate else None
        scope_docs = [a,b,*extras]+([alias] if alias else [])
        random.Random(qid).shuffle(scope_docs)
        documents.extend(scope_docs)
        questions.append(dict(id=qid, project=project, family=family, language=lang, query=query,
                              scope=scope, selection_limit=LIMITS[bucket][lang]))
        needed = [a,b] if bucket!="insufficient" else []
        gold[qid] = dict(capacity_class=bucket, scenario=scenario, required=[x["key"] for x in needed],
                         facts=[dict(claim=x["body"], spans=[anchor(x)]) for x in needed],
                         equivalent={a["key"]:[alias["key"]]} if alias else {})
        if alias:
            alternatives[qid] = {a["key"]:[anchor(alias)]}
    assert counts == {"en":20,"zh":20}
    assert len({x["family"] for x in questions})==40
    return dict(documents=documents, questions=questions), dict(cases=gold, equivalent_spans=alternatives)


if __name__ == "__main__":
    public, gold = compile_rows()
    for name, value in (("public.json", public), ("gold.json", gold)):
        (ROOT/name).write_text(json.dumps(value, ensure_ascii=False, indent=2)+"\n",encoding="utf8",newline="\n")
