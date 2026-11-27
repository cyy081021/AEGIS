"""Compile hand-authored ordinary-document cases into sealed public and gold data.

No model, retrieval runner, network access, or non-stdlib dependencies are used.
"""
from __future__ import annotations

import hashlib
import json
import unicodedata
from collections import Counter
from pathlib import Path

OUT = Path(__file__).resolve().parent
FIXTURES = OUT.parent

# Each authored document gives (title, edition, current, body, optional language).
# A fact gives (claim, [(zero-based document position, exact supporting sentence)]).
# An equivalent gives (canonical position, alternative position, confirming sentence).
EN = [
    dict(
        family="foxglint-repair-tray",
        scenario="edition-pair",
        query="A maker is returning one tool tray. How did its maximum loan term change from 2024 to 2026?",
        scope=("compare", "2024", "2026"),
        docs=[
            ("Tool tray sign-out sheet", "2024", False,
             "In 2024, the maximum loan for an assembled tool tray is four calendar days. Individual spare handles have a separate ledger."),
            ("Tray storage card", "2026", True,
             "Tool trays go on the middle shelf after the inventory check. Leave broken latches open so the custodian can spot them."),
            ("Workshop counter circular", "2026", True,
             "From 2026, an assembled tool tray may be borrowed for up to seven calendar days. A tray still has to be signed out at the counter."),
        ],
        facts=[
            ("The 2024 maximum was four calendar days.",
             [(0, "In 2024, the maximum loan for an assembled tool tray is four calendar days.")]),
            ("The 2026 maximum is seven calendar days.",
             [(2, "From 2026, an assembled tool tray may be borrowed for up to seven calendar days.")]),
        ],
    ),
    dict(
        family="mist-cairn-printroom",
        scenario="joint-condition",
        query="If I bring a plate still damp from rinsing, when should I drop it off and what must go on the sleeve?",
        docs=[
            ("Cabinet card", "2026", True,
             "Unclaimed proof copies are cleared on Fridays. Place discarded wrappers in the tall bin beside the drying rack."),
            ("Receiving window", "2026", True,
             "Rinsed plates that are still damp are accepted only in the last fifteen minutes of the Wednesday session."),
            ("Plate sleeve instructions", "2026", True,
             "For a damp rinsed plate, put the member number and the word WET on the sleeve before handover."),
        ],
        facts=[
            ("Drop off in the last fifteen minutes of the Wednesday session.",
             [(1, "Rinsed plates that are still damp are accepted only in the last fifteen minutes of the Wednesday session.")]),
            ("Mark the sleeve with the member number and WET.",
             [(2, "For a damp rinsed plate, put the member number and the word WET on the sleeve before handover.")]),
        ],
    ),
    dict(
        family="tallow-spur-lanterns",
        scenario="same-scope-disagreement",
        query="Do the currently issued notes agree about whether an unlit paper lantern can go through the north door on a Saturday?",
        docs=[
            ("Saturday entrance volunteer card", "2026", True,
             "On Saturday, volunteers may admit visitors carrying an unlit paper lantern through the north door."),
            ("North door steward note", "2026", True,
             "On Saturday, do not admit visitors carrying an unlit paper lantern through the north door."),
            ("Lantern repair sign", "2026", True,
             "Set torn paper lanterns on the repair bench. Adhesive is in the shallow drawer marked paper."),
        ],
        facts=[
            ("One current note allows Saturday admission at the north door with an unlit paper lantern.",
             [(0, "On Saturday, volunteers may admit visitors carrying an unlit paper lantern through the north door.")]),
            ("Another current note forbids the same Saturday admission.",
             [(1, "On Saturday, do not admit visitors carrying an unlit paper lantern through the north door.")]),
        ],
    ),
    dict(
        family="quartz-harbor-seed-exchange",
        scenario="named-edition",
        query="For the blue-card edition, what goes in the blank circle when I leave a packet of beans for exchange?",
        scope=("edition", "blue-card"),
        docs=[
            ("Green card leaflet", "green-card", True,
             "Enter the grower's initials in the circle for every packet. Write the harvest year in the second square."),
            ("Blue card folding diagram", "blue-card", False,
             "Close the packet with one horizontal fold. Do not put adhesive across the tear line."),
            ("Blue card example panel", "blue-card", False,
             "For bean packets, write the harvest month in the circle on the blue card. Leave the grower's initials outside the circle."),
        ],
        facts=[
            ("The blue card circle for beans is for the harvest month.",
             [(2, "For bean packets, write the harvest month in the circle on the blue card.")]),
        ],
    ),
    dict(
        family="ivory-gully-shelving",
        scenario="date-applicability",
        query="I brought back a map sleeve on 18 March 2025. Which shelf did the rules assign to that return on that date?",
        scope=("all",),
        docs=[
            ("Premises change bulletin", "2025-b", False,
             "The new shelf routing takes effect on 1 April 2025. Before 1 April, use the winter return card."),
            ("New routing card", "2026", True,
             "Since 1 April 2025, returned map sleeves go on the library cart marked D."),
            ("Winter return card", "2025-a", False,
             "Under the winter return card, returned map sleeves go on the low shelf marked B."),
        ],
        facts=[
            ("On 18 March, the winter card still governed and assigned shelf B.", [
                (0, "Before 1 April, use the winter return card."),
                (2, "Under the winter return card, returned map sleeves go on the low shelf marked B."),
            ]),
        ],
    ),
    dict(
        family="reedglass-donation-counter",
        scenario="cross-language",
        query="Can I leave glass beads after the welcome desk closes, and if so how do I mark their container?",
        docs=[
            ("晚间接收安排", "2026", True,
             "迎宾台关门后仍可把玻璃珠放进内门旁的蓝色捐赠箱。请勿在箱中投入散装物品。", "zh"),
            ("Bead donation labels", "2026", True,
             "Mark the closed bead container with the donor initials and the count, not an estimated weight."),
            ("Daytime cloakroom rota", "2026", True,
             "The welcome desk closes when the last daytime visitor has collected their coat. A volunteer checks the coat rail."),
        ],
        facts=[
            ("After closing, leave the beads in the blue donation box beside the inner door.",
             [(0, "迎宾台关门后仍可把玻璃珠放进内门旁的蓝色捐赠箱。")]),
            ("Mark donor initials and bead count on the closed container.",
             [(1, "Mark the closed bead container with the donor initials and the count, not an estimated weight.")]),
        ],
    ),
    dict(
        family="cricket-fern-garden-slots",
        scenario="conditional-exception",
        query="Is the second plot visit on a weekday free if it is for the same household and an unexpected frost cancelled the first one?",
        docs=[
            ("Regular appointments", "2026", True,
             "A normal repeat weekday plot visit is ten credits for the household."),
            ("Frost rebooking notice", "2026", True,
             "A household's next weekday visit carries no charge if frost cancelled its first booking."),
            ("Saturday visits sheet", "2026", True,
             "Saturday plot visits are booked through the weekend desk. The receipt lists an individual visitor rather than a household."),
        ],
        facts=[
            ("Yes. The next weekday visit is free for the household after a first booking cancelled by frost.",
             [(1, "A household's next weekday visit carries no charge if frost cancelled its first booking.")]),
        ],
    ),
    dict(
        family="osier-dawn-music-cases",
        scenario="equivalent-records",
        query="What is the minimum resting time for a repaired cello case after the wax has been applied?",
        docs=[
            ("Bow wrapping note", "2026", True,
             "Wrap cleaned cello bows for two hours before taking them off the bench. Waxed cases are kept on the other side."),
            ("Case finishing instruction", "2026", True,
             "After applying wax to a repaired cello case, leave it untouched for at least six hours."),
            ("Evening shift board", "2026", True,
             "A repaired cello case that has just been waxed must rest for six hours or longer before handling."),
        ],
        facts=[
            ("The minimum is six hours after waxing.",
             [(1, "After applying wax to a repaired cello case, leave it untouched for at least six hours.")]),
        ],
        equivalent=[(1, 2, "A repaired cello case that has just been waxed must rest for six hours or longer before handling.")],
    ),
    dict(
        family="slate-wing-proof-cylinders",
        scenario="paraphrase",
        query="I joined the two loose proof sheets again with the printed sides facing in. What goes on the return tube?",
        docs=[
            ("Proof packing instruction", "2026", True,
             "When reuniting detached proof pairs with the printed faces inward, start the return tube label with IN and add the press number."),
            ("Mounted proof table", "2026", True,
             "A proof mounted with printed faces out uses an OUT label followed by the frame number."),
            ("Tube intake register", "2026", True,
             "For rejoined proof pairs packed with print facing in, add the packing date after the press number on the tube label."),
        ],
        facts=[
            ("Start with IN, then add the press number.",
             [(0, "When reuniting detached proof pairs with the printed faces inward, start the return tube label with IN and add the press number.")]),
            ("Add the packing date after the press number.",
             [(2, "For rejoined proof pairs packed with print facing in, add the packing date after the press number on the tube label.")]),
        ],
    ),
    dict(
        family="hush-pebble-armchairs",
        scenario="boundary-inclusion",
        query="The wheelbase is exactly 72 centimetres. Am I allowed to roll this display chair through the side corridor?",
        docs=[
            ("Side corridor access card", "2026", True,
             "A display chair may use the side corridor when its wheelbase is no greater than 72 cm."),
            ("Corridor mat replacement", "2026", True,
             "New mats for the side corridor are cut to 72 cm wide. Their ends can curl in cold weather."),
        ],
        facts=[
            ("Yes. The upper boundary of 72 cm is inclusive.",
             [(0, "A display chair may use the side corridor when its wheelbase is no greater than 72 cm.")]),
        ],
    ),
    dict(
        family="blue-burr-field-binders",
        scenario="procedural-combination",
        query="How do I prepare a field binder with a loose photo for overnight intake, and where should I put it?",
        docs=[
            ("Binder repair handout", "2026", True,
             "Replace a split spine with a clean paper cover. Permanent repairs take place in the afternoon."),
            ("Overnight photo handling", "2026", True,
             "Before overnight intake, slide a loose photo into an unsealed paper pocket on the binder's inside front cover."),
            ("Night intake drawer chart", "2026", True,
             "A field binder prepared for overnight intake goes in the drawer labelled N2."),
        ],
        facts=[
            ("Put the loose photo in an unsealed paper pocket inside the front cover.",
             [(1, "Before overnight intake, slide a loose photo into an unsealed paper pocket on the binder's inside front cover.")]),
            ("Put the prepared binder in drawer N2.",
             [(2, "A field binder prepared for overnight intake goes in the drawer labelled N2.")]),
        ],
    ),
    dict(
        family="sun-lattice-translation-booking",
        scenario="cross-language-edition",
        query="Compare the cedar and birch instructions. How long can an evening translation booth be booked under each?",
        scope=("compare", "cedar", "birch"),
        docs=[
            ("杉版翻译间值班牌", "cedar", False,
             "杉版晚间翻译间，每个预约最多使用二十五分钟。白天预约另开表格。", "zh"),
            ("Birch evening timetable", "birch", True,
             "The birch timetable allows an evening translation booth booking of up to forty minutes."),
            ("Cedar cleaning slot note", "cedar", False,
             "Evening translation booths are wiped at closing. Keep spare cloths in the trunk during opening hours."),
        ],
        facts=[
            ("The cedar version allowed 25 minutes.",
             [(0, "杉版晚间翻译间，每个预约最多使用二十五分钟。")]),
            ("The birch version allows 40 minutes.",
             [(1, "The birch timetable allows an evening translation booth booking of up to forty minutes.")]),
        ],
    ),
    dict(
        family="hemlock-rill-evening-museum",
        scenario="three-source-join",
        query="For the one July evening when the sprig workshop starts late, when should I arrive, which entrance should I use, and what should I show?",
        docs=[
            ("July workshop calendar", "2026", True,
             "The only late-start evening for the sprig workshop this July is the 17 July session, when visitors should arrive at 18:35."),
            ("17 July entry arrangement", "2026", True,
             "Visitors for the 17 July late-start sprig workshop enter through the river gate because the main lift is being serviced."),
            ("Evening workshop admissions slip", "2026", True,
             "Sprig workshop evening visitors show either the printed booking slip or its QR picture."),
            ("Craft tables inventory", "2026", True,
             "Table legs are folded after the last workshop. Put borrowed scissors back in the low tray."),
        ],
        facts=[
            ("Arrive at 18:35 on 17 July.",
             [(0, "The only late-start evening for the sprig workshop this July is the 17 July session, when visitors should arrive at 18:35.")]),
            ("Use the river gate.",
             [(1, "Visitors for the 17 July late-start sprig workshop enter through the river gate because the main lift is being serviced.")]),
            ("Show the printed booking slip or its QR picture.",
             [(2, "Sprig workshop evening visitors show either the printed booking slip or its QR picture.")]),
        ],
    ),
    dict(
        family="violet-mast-kiln-board",
        scenario="bounded-passage",
        query="For a piece in the waiting rack labelled OUTSIDE, how can I tell that today's kiln run includes it, and when can I collect it?",
        docs=[
            ("Kiln room housekeeping", "2026", True,
             "The chalkboard is wiped at the end of the week. Put the clean aprons in the soft bin without folding the ties. "
             "The fire-safe ledge may be used for flat tongs, dry cloth holders and the spare long brush. "
             "At close, move the wet trays off the ledge and empty the dust pan. Write the shelf date on the green clipboard. "
             "Keep the door hook unobstructed when the kiln room is staffed. Stack spare bricks along the inner wall. "
             "A bench marked OUTSIDE stands by the garden entrance, where garden tools sometimes wait for collection. "
             "No workshop labels are stored at that entrance; report faded labels to the day custodian."),
            ("Loading tags", "2026", True,
             "A piece in the kiln waiting rack labelled OUTSIDE is included today only when it also has a square orange tag clipped on the handle."),
            ("Release times", "2026", True,
             "An OUTSIDE-rack piece from today's confirmed run may be collected after 16:45 on the following day."),
            ("Glaze samples registry", "2026", True,
             "Sample tile colours are copied onto the white board each month. The colour names can be read under the wall lamp. "
             "Keep the spare tile markers closed when not in use. Each team has its own cloth and sample tray. "
             "Write faulty number stamps on the notice board beside the room key. If a tray is lost, give its shelf letter to the desk. "
             "No teams may move sample tiles to the waiting rack until the colour registration has been copied in full."),
        ],
        facts=[
            ("A square orange tag clipped on the handle means the piece is in today's run.",
             [(1, "A piece in the kiln waiting rack labelled OUTSIDE is included today only when it also has a square orange tag clipped on the handle.")]),
            ("Collect after 16:45 on the following day.",
             [(2, "An OUTSIDE-rack piece from today's confirmed run may be collected after 16:45 on the following day.")]),
        ],
    ),
    dict(
        family="opal-tern-mat-receipts",
        scenario="undated-applicability",
        query="What return deadline applied to my mat loan if I borrowed it around the shift to the new procedure?",
        scope=("compare", "old-card", "new-card"),
        docs=[
            ("Former mat return card", "old-card", False,
             "The former procedure requires mat returns by 13:00."),
            ("New mat return card", "new-card", True,
             "The new procedure requires mat returns by 17:00. The office calendar announces its first day of use."),
            ("Mat checkout log example", "new-card", True,
             "If the office calendar is missing, write the day number in pencil. The printed example leaves the procedure column empty."),
        ],
        missing=["The loan date and the first day of the new procedure are absent."],
    ),
    dict(
        family="low-mallow-apron-stall",
        scenario="condition-not-stated",
        query="Under the current instructions, is the refund still payable if a borrowed apron has a small stain?",
        docs=[
            ("Borrowing receipt", "2026", True,
             "A refund of the apron deposit is normally paid on return. Bring the numbered slip to the till."),
            ("Apron storage note", "2026", True,
             "Place damp or stained aprons in the separate laundry bag. Mark tears in the repair register."),
            ("Costume hire rules", "2026", True,
             "A stained costume may lose part of its deposit. Apron loans are a separate scheme."),
        ],
        missing=["No current apron policy addresses how a stain affects the refund."],
    ),
    dict(
        family="fennel-cove-foldout-map",
        scenario="foreign-scope",
        query="What is the fee for a second copy of the current junior route foldout?",
        docs=[
            ("Junior route leaflet", "2026", True,
             "The first copy of the junior route foldout is supplied at the welcome counter."),
            ("Adult route desk", "2026", True,
             "An additional copy of the adult route foldout costs two credits. Junior route copies have a separate print tray."),
            ("Junior previous edition price", "2025", False,
             "In the previous season, a second junior route foldout was one credit."),
        ],
        missing=["No eligible current record sets the fee for a second junior copy."],
    ),
    dict(
        family="chalk-hazel-parcel-bench",
        scenario="missing-action-timing",
        query="How long after a delivery text is sent can I still collect my parcel from the supervised bench?",
        docs=[
            ("Text template", "2026", True,
             "The delivery text identifies the bench and parcel code. Read the code to the supervisor."),
            ("Unsupervised box guide", "2026", True,
             "Parcels in the unsupervised box are moved at 16:00. The collector may take one without reading out a text code."),
            ("Supervised bench signage", "2026", True,
             "Check in with the supervisor and keep the text code visible until the parcel is handed over."),
        ],
        missing=["No eligible source specifies a time limit after the supervised-bench text."],
    ),
    dict(
        family="dovetail-aster-choir-urn",
        scenario="no-evidence-from-label",
        query="Can I refill the shared tea urn with water drawn from the rain barrel in the choir yard?",
        docs=[
            ("Choir yard notice", "2026", True,
             "Use the rain barrel to water the outside planter boxes. Close the lid between uses."),
            ("Tea urn cleaning", "2026", True,
             "Rinse the shared tea urn before practice and dry the tap handle afterwards."),
            ("Kettle supply note", "2026", True,
             "The small labelled kettle is filled at the sink. It is separate from the shared tea urn."),
        ],
        missing=["The eligible documents do not specify permitted water for filling the shared tea urn."],
    ),
    dict(
        family="rose-skein-table-fobs",
        scenario="missing-exchange-term",
        query="I was told I could exchange a worn table fob. How many replacements can I get in a month?",
        docs=[
            ("旧牌换领说明", "2026", True,
             "旧号码牌磨损可到登记窗口换领，须带旧牌和会员卡。换领时会在会员卡背面打孔。", "zh"),
            ("Lost fob rules", "2026", True,
             "A lost table fob can be replaced once per month. A worn fob that is returned is processed as an exchange."),
            ("Number stamp notes", "2026", True,
             "Each punch has a simple stamp symbol. Do not change the stamp without updating the printed register."),
        ],
        missing=["The once-per-month statement only covers losses; no eligible text limits worn-fob exchanges."],
    ),
]


ZH = [
    dict(
        family="lugu-north-inkcase",
        scenario="edition-pair",
        query="炉谷北的刻字坊把墨匣托盘带出馆外时，松纹版和石纹版的借用天数上限各是多少？",
        scope=("compare", "pine", "stone"),
        docs=[
            ("松纹借具页", "pine", False,
             "松纹版规定，墨匣托盘外借最多三晚。白天馆内使用不记入外借登记。"),
            ("石纹托盘清洁牌", "stone", True,
             "擦净墨痕后把托盘竖着靠在夹板上，勿把清洁液倒回墨碟。"),
            ("石纹借具页", "stone", True,
             "石纹版将墨匣托盘外借上限设为五晚。外借登记仍在走廊尽头的窗口办理。"),
        ],
        facts=[
            ("松纹版上限三晚。", [(0, "松纹版规定，墨匣托盘外借最多三晚。")]),
            ("石纹版上限五晚。", [(2, "石纹版将墨匣托盘外借上限设为五晚。")]),
        ],
    ),
    dict(
        family="yulan-wick-cards",
        scenario="date-applicability",
        query="我在 2025 年 5 月 27 日给玉岚灯绳角送了布样，按当天有效的放置规则该交到哪个格？",
        scope=("all",),
        docs=[
            ("新旧格位衔接页", "2025-bridge", False,
             "乙号放置牌从 2025 年 6 月 2 日才使用；在此之前按甲号牌办理。"),
            ("乙号放置牌", "current", True,
             "捐来的灯绳布样放到凹墙右侧的第六格。新麻绳另交楼下。"),
            ("甲号放置牌", "2025-a", False,
             "灯绳用布样请放到窄橱第二格，纸袋无需封口。"),
        ],
        facts=[
            ("5 月 27 日仍适用甲号牌，应放到窄橱第二格。", [
                (0, "乙号放置牌从 2025 年 6 月 2 日才使用；在此之前按甲号牌办理。"),
                (2, "灯绳用布样请放到窄橱第二格，纸袋无需封口。"),
            ]),
        ],
    ),
    dict(
        family="sangridge-grey-signs",
        scenario="same-scope-disagreement",
        query="带一枚灰色导览牌的人，周日能不能从桑簏展间后门进？现行说明是否一致？",
        docs=[
            ("后门看守牌", "2026", True,
             "周日持灰色导览牌的人可以从后门进入桑簏展间，不必改走前廊。"),
            ("前廊意见卡", "2026", True,
             "周日的访客可以在前廊桌上投放意见卡。只发一张空白卡。"),
            ("周日门岗表", "2026", True,
             "周日即使持灰色导览牌也不得从后门进入桑簏展间，应改走前廊。"),
        ],
        facts=[
            ("一份同日同条件的现行说明允许从后门进。", [(0, "周日持灰色导览牌的人可以从后门进入桑簏展间，不必改走前廊。")]),
            ("另一份同日同条件的现行说明禁止从后门进，因此规定冲突。", [(2, "周日即使持灰色导览牌也不得从后门进入桑簏展间，应改走前廊。")]),
        ],
    ),
    dict(
        family="shao-islet-sample-flags",
        scenario="named-edition",
        query="绍渚石粉样本采用 2024 版编号纸时，样本遇雨变色的日期应写在哪一栏？",
        scope=("edition", "2024"),
        docs=[
            ("新版易变色样本说明", "2026", True,
             "使用 2026 版编号纸时，将遇雨变色日期记入第三栏。"),
            ("旧纸格线注释", "2024", False,
             "2024 版用细线分开前三栏，表角打印档案柜号。"),
            ("雨色样本旧例", "2024", False,
             "2024 版编号纸的第一栏用于填写样本遇雨后发生变色的日期。"),
        ],
        facts=[
            ("按 2024 版，变色日期填在第一栏。", [(2, "2024 版编号纸的第一栏用于填写样本遇雨后发生变色的日期。")]),
        ],
    ),
    dict(
        family="jingbo-tuning-trays",
        scenario="joint-condition",
        query="潮湿的颤音片要送到静泊试音桌，请问在什么时段可以送，到场前要在袋上写什么？",
        docs=[
            ("纸袋预处理", "2026", True,
             "潮湿的颤音片以透气纸袋盛放，袋上注明送交者姓氏和台架编号。"),
            ("试音器晾晒说明", "2026", True,
             "潮气重时把备用试音器立在窗棂边。请用空纸卷架托住尾端。"),
            ("每周接收班表", "2026", True,
             "送交潮湿颤音片的接收时段为每周一 14:10 至 14:40。"),
        ],
        facts=[
            ("送交时段为周一 14:10 至 14:40。", [(2, "送交潮湿颤音片的接收时段为每周一 14:10 至 14:40。")]),
            ("袋上写姓氏和台架编号。", [(0, "潮湿的颤音片以透气纸袋盛放，袋上注明送交者姓氏和台架编号。")]),
        ],
    ),
    dict(
        family="muyu-lathe-bobbin",
        scenario="cross-language",
        query="暮浴工坊的纺锤卷轴能在值班桌收摊以后还吗？能的话要在哪登记旧牌号码？",
        docs=[
            ("Night return desk note", "2026", True,
             "After the duty table closes, put returned spindle bobbins in the shallow tray next to the service window.", "en"),
            ("夜间归还补记", "2026", True,
             "夜归纺锤卷轴的旧牌号码填在浅盘旁的红皮本，不用把旧牌贴到窗框上。"),
            ("纺锤拭布领用卡", "2026", True,
             "清洁拭布可以在值班桌收摊前领取。编号笔收在拭布箱的夹层内。"),
        ],
        facts=[
            ("可以，打烊后放进服务窗边的浅盘。", [(0, "After the duty table closes, put returned spindle bobbins in the shallow tray next to the service window.")]),
            ("旧牌号码登记在浅盘边的红皮本。", [(1, "夜归纺锤卷轴的旧牌号码填在浅盘旁的红皮本，不用把旧牌贴到窗框上。")]),
        ],
    ),
    dict(
        family="hexi-night-swatch",
        scenario="conditional-exception",
        query="荷汐染场的试布普通收件到几点？如果联络员证明是电车停运耽误的呢？",
        docs=[
            ("夜间补收例外", "2026", True,
             "提交联络员的电车停运证明，可在当晚 20:10 之前补交试布。"),
            ("试布晾晒牌", "2026", True,
             "冬季染过的试布晾在低杆上，未染的一律放在收件底柜。"),
            ("普通收件台牌", "2026", True,
             "试布普通收件在 18:30 截止。例外由补收通知单独说明。"),
        ],
        facts=[
            ("普通收件截止 18:30。", [(2, "试布普通收件在 18:30 截止。")]),
            ("电车停运且有联络员证明的可补交至当晚 20:10。", [(0, "提交联络员的电车停运证明，可在当晚 20:10 之前补交试布。")]),
        ],
    ),
    dict(
        family="lianggao-oblong-slates",
        scenario="equivalent-records",
        query="梁皋石板刻完保护蜡以后，最早隔多久才能搬动？",
        docs=[
            ("板棚收尾卡", "2026", True,
             "刷完保护蜡至少要等八小时，才可以搬挪长条刻板。"),
            ("短条橡皮收件卡", "2026", True,
             "短条印章盘盖好后两个小时检查一次。长条刻板另放板棚。"),
            ("保护蜡操作页", "2026", True,
             "长条刻板涂上保护蜡后，须静置至少八小时再搬动。"),
        ],
        facts=[
            ("至少静置八小时后才能搬。", [(2, "长条刻板涂上保护蜡后，须静置至少八小时再搬动。")]),
        ],
        equivalent=[(2, 0, "刷完保护蜡至少要等八小时，才可以搬挪长条刻板。")],
    ),
    dict(
        family="qingshan-catalog-cards",
        scenario="paraphrase",
        query="我只把给复印员看的索引卡转正了，没有补字。送回时袋口的简写怎么排？",
        docs=[
            ("旧目录补字登记", "2026", True,
             "抄录员补字后要在袋口写 COPY，后跟文库号。"),
            ("影印件方向核对单", "2026", True,
             "只校正索引卡朝向、不修改字迹时，袋口先写 TURN，随后填写卡架编号。"),
            ("传递袋签收台", "2026", True,
             "索引卡仅转向的回件，在卡架编号后还须加上复核人座号。"),
        ],
        facts=[
            ("先写 TURN，再写卡架编号。", [(1, "只校正索引卡朝向、不修改字迹时，袋口先写 TURN，随后填写卡架编号。")]),
            ("最后加复核人座号。", [(2, "索引卡仅转向的回件，在卡架编号后还须加上复核人座号。")]),
        ],
    ),
    dict(
        family="xiluan-puppet-frame",
        scenario="boundary-inclusion",
        query="西鸾影偶的折叠木架净宽刚好 41 厘米，能走小件交付窗口吗？",
        docs=[
            ("小件窗口尺寸规定", "2026", True,
             "折叠木架净宽不足 41 厘米方可从小件窗口交付，恰为 41 厘米须转大件窗口。"),
            ("影偶台边挡板标注", "2026", True,
             "台边挡板的净宽是 41 厘米。挡板装妥后不得遮住墙上的窗口号牌。"),
        ],
        facts=[
            ("不能，刚好 41 厘米要走大件窗口。", [(0, "折叠木架净宽不足 41 厘米方可从小件窗口交付，恰为 41 厘米须转大件窗口。")]),
        ],
    ),
    dict(
        family="douhe-paper-kite-store",
        scenario="procedural-combination",
        query="斗禾的纸鸢尾带散开了，要放进夜存箱。要先怎么收，存时用几号箱？",
        docs=[
            ("夜存箱位图", "2026", True,
             "尾带散开的纸鸢打包后夜存到 7 号箱，返修登记另放。"),
            ("夜间整理操作牌", "2026", True,
             "散开的尾带先压进纸夹，纸夹要插在纸鸢外套的右侧，不贴胶带。"),
            ("短尾样品绑扎单", "2026", True,
             "短尾陈列样品可用棉线绑束，成品存放归别的工作台。"),
        ],
        facts=[
            ("尾带压入纸夹，纸夹放在外套右侧，勿贴胶带。", [(1, "散开的尾带先压进纸夹，纸夹要插在纸鸢外套的右侧，不贴胶带。")]),
            ("打包后用 7 号箱。", [(0, "尾带散开的纸鸢打包后夜存到 7 号箱，返修登记另放。")]),
        ],
    ),
    dict(
        family="qiulu-window-rentals",
        scenario="cross-language-edition",
        query="请比较雾版和晴版。给秋芦彩窗的志愿灯座借用预约，最晚可延到几点取？",
        scope=("compare", "fog", "clear"),
        docs=[
            ("Fog revision checkout", "fog", False,
             "Under the fog revision, the latest make-up pickup for a reserved volunteer lamp base is 15:20.", "en"),
            ("晴版窗口通知", "clear", True,
             "晴版志愿灯座预约，补取最晚可延至 16:05，取回后仍须清点底座。"),
            ("雾版备用灯皮领用牌", "fog", False,
             "备用灯皮可在 15:20 前交回，但雨天请先掀开遮布检查编号。"),
        ],
        facts=[
            ("雾版最晚 15:20。", [(0, "Under the fog revision, the latest make-up pickup for a reserved volunteer lamp base is 15:20.")]),
            ("晴版最晚 16:05。", [(1, "晴版志愿灯座预约，补取最晚可延至 16:05，取回后仍须清点底座。")]),
        ],
    ),
    dict(
        family="ruxi-metal-box-demo",
        scenario="three-source-join",
        query="榕汐 10 月唯一一场晚开门的铜盒展演，我要几点报到、走哪个门、带什么？",
        docs=[
            ("单月排期", "2026", True,
             "铜盒展演 10 月仅在 8 日晚开门，预约者 19:12 报到。"),
            ("临时门廊导向图", "2026", True,
             "10 月 8 日的晚开门铜盒展演，预约观众从锅房门进入。"),
            ("展演入场核对项", "2026", True,
             "铜盒展演预约者出示编号纸票，或出示同一纸票的照片。"),
            ("临时室内设施通讯", "2026", True,
             "开门信号声结束后拉起外廊横杆。内侧盒架切勿移动。"),
        ],
        facts=[
            ("10 月 8 日 19:12 报到。", [(0, "铜盒展演 10 月仅在 8 日晚开门，预约者 19:12 报到。")]),
            ("从锅房门进入。", [(1, "10 月 8 日的晚开门铜盒展演，预约观众从锅房门进入。")]),
            ("带编号纸票或其照片。", [(2, "铜盒展演预约者出示编号纸票，或出示同一纸票的照片。")]),
        ],
    ),
    dict(
        family="xinzao-straw-painting-desk",
        scenario="bounded-passage",
        query="新藻草画桌的待领件贴有 OUT 标签，我怎么判断属于今天这一批，哪个时点以后可以去取？",
        docs=[
            ("年度桌面摆放章程", "2026", True,
             "铺布四角绷平，拐角不得压入抽屉缝。草画桌的工具均在借用签名后从后窗架取出。"
             "日清点单随桌脚立牌一起收存。后窗的擦手巾须展开晾干，清洗时不得与染色布放在一个盆。"
             "散页和褶皱的纸不必烘，放进备用夹即可。旧的 OUT 牌可保存作桌号标记，写字面有破损则由排班员处理。"
             "本章程供日常桌面保洁参考，领件时间以领件卡为准。"),
            ("当天标记", "2026", True,
             "贴有 OUT 标签的待领草画，另盖一枚紫色圆章才属于当天批次。"),
            ("周值班纪要", "2026", True,
             "早班检查竹杆及其绳套，晚班核对围栏标签是否完整。出现特殊风向时可将草画桌横移到窗下，"
             "但横移后需抬高外侧边沿以便出入。样张归档请用棕夹，一次放不超过三份。"
             "下班登记若没有空行，可在背面续写。纪要只记录杂务安排。"),
            ("批次领件卡", "2026", True,
             "当天批次的 OUT 草画可自次日 15:35 起领取。"),
        ],
        facts=[
            ("有 OUT 标签且另盖紫色圆章属于当天批次。", [(1, "贴有 OUT 标签的待领草画，另盖一枚紫色圆章才属于当天批次。")]),
            ("次日 15:35 起可领取。", [(3, "当天批次的 OUT 草画可自次日 15:35 起领取。")]),
        ],
    ),
    dict(
        family="linde-folding-screens",
        scenario="undated-applicability",
        query="林德小库从橙签换成棕签前后，我借的折屏到底要在哪一天交回？",
        scope=("compare", "orange", "brown"),
        docs=[
            ("橙签借屏说明", "orange", False,
             "橙签借屏预约须在第三天闭馆前交回。"),
            ("棕签借屏说明", "brown", True,
             "棕签预约须在第五天闭馆前交回。切换当天的开始时间由借屏台公示。"),
            ("折屏转放提醒", "brown", True,
             "临时转放不更新借用日期。转放点不保存借用台的公示原件。"),
        ],
        missing=["借用登记采用何版和切换公示时间均未给出，无法判定这次借屏的截止日。"],
    ),
    dict(
        family="dongyue-glass-wipers",
        scenario="condition-not-stated",
        query="冬月台借的玻璃擦布还回去时有一块破边，押金照退吗？",
        docs=[
            ("擦布押金条", "2026", True,
             "归还玻璃擦布时到押金窗口出示号码条办理退款。"),
            ("擦布报修桶标牌", "2026", True,
             "若擦布破边，请同完整擦布分开投放，将破边面朝外。"),
            ("玻璃托板租借", "2026", True,
             "玻璃托板若有破角将扣部分押金。擦布单独借还，不按此表计费。"),
        ],
        missing=["现行资料未说明擦布破边是否影响押金退款。"],
    ),
    dict(
        family="pingce-reuse-stamp",
        scenario="foreign-scope",
        query="坪册通行纪念簿小朋友盖到第二枚复用章多少钱？",
        docs=[
            ("童版换章台说明", "2026", True,
             "童版纪念簿可在换章台领取第一枚复用章。不支持大人版登记。"),
            ("大人版补盖说明", "2026", True,
             "成人纪念簿的第 2 枚复用章收费 5 点。童版走另一张记录单。"),
            ("旧童版试运行单", "2025", False,
             "试运行期童版补盖第二枚复用章收费 2 点。"),
        ],
        missing=["现行童版记录没有给出第二枚复用章的费用。"],
    ),
    dict(
        family="weiran-toolkit-approval",
        scenario="missing-action-timing",
        query="收到葦岚借具角的审批消息后，现场最迟可以拖到什么时候领出烙花工具袋？",
        docs=[
            ("审批短讯样张", "2026", True,
             "审批短讯只列工具袋编号和审批人缩写。领取者核对借具名：烙花工具袋。"),
            ("到件领袋指示牌", "2026", True,
             "领取烙花工具袋前报短讯编号，领袋时签字。"),
            ("纸样自提规定", "2026", True,
             "结束工作日的 16:30 清空纸样自提篮。纸样不是借具，不用等待审批。"),
        ],
        missing=["没有记录审批消息发出后领取烙花工具袋的最迟时间。"],
    ),
    dict(
        family="keshan-ink-recipes",
        scenario="no-evidence-from-label",
        query="刻山工艺台的公共水性墨槽，可以用角落收集桶里的回用水添墨吗？",
        docs=[
            ("收集桶用途牌", "2026", True,
             "回用水用于润湿室外粉尘扫把。不直接用于清洗画刷。"),
            ("公共墨槽收尾牌", "2026", True,
             "每次作业后擦净公共水性墨槽的外壁，剩墨盖好。"),
            ("小盒墨试用卡", "2026", True,
             "方盒墨套件有独立供水壶。此套件与公共墨槽分开管理。"),
        ],
        missing=["没有文件规定回用水可否加入公共水性墨槽。"],
    ),
    dict(
        family="meiyuan-red-tokens",
        scenario="missing-exchange-term",
        query="梅苑茶包柜的红色号码签磨到看不清了，商家每个季度允许我换几张？",
        docs=[
            ("磨损签账页", "2026", True,
             "带上磨损的红色号码签和本人的兑换册到窗口，旧签留下，现场领取一张新签。"),
            ("Lost red tokens", "2026", True,
             "A lost red token can be replaced at most once per quarter. Returned worn tokens use the exchange desk.", "en"),
            ("日常签号核对", "2026", True,
             "色签样板夹在记录册头页，旧样板不与兑换单合订。"),
        ],
        missing=["遗失补发的每季限制未适用于交回磨损签的换领；资料无换领张数上限。"],
    ),
]


def dump(name, value):
    raw = (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
    (OUT / name).write_bytes(raw)
    return hashlib.sha256(raw).hexdigest()


def locate(document, quoted):
    actual = document["body"].encode("utf-8")
    excerpt = quoted.encode("utf-8")
    assert excerpt and actual.count(excerpt) == 1, (document["key"], quoted)
    start = actual.index(excerpt)
    end = start + len(excerpt)
    assert actual[start:end].decode("utf-8") == quoted
    return {
        "document": document["key"],
        "start": start,
        "end": end,
        "sha256": hashlib.sha256(actual[start:end]).hexdigest(),
    }


def eligible(doc, mode, editions):
    if mode in ("compare", "edition"):
        return doc["edition"] in editions
    if mode == "current":
        return doc["current"]
    assert mode == "all"
    return True


def historical_values():
    fields = {
        "family": {"family", "manual_family"},
        "query": {"query", "question", "goal"},
        "body": {"body", "text"},
    }
    observed = {key: set() for key in fields}

    def collect(value):
        if isinstance(value, dict):
            for key, item in value.items():
                if isinstance(item, str):
                    for group, names in fields.items():
                        if key in names:
                            observed[group].add(normalize(item))
                else:
                    collect(item)
        elif isinstance(value, list):
            if len(value) == 2 and all(isinstance(item, str) for item in value):
                observed["body"].add(normalize(value[1]))
            else:
                for item in value:
                    collect(item)

    for path in sorted(FIXTURES.rglob("*.json")):
        if not path.is_relative_to(OUT):
            collect(json.loads(path.read_bytes()))
    for path in sorted(FIXTURES.rglob("families.txt")):
        if not path.is_relative_to(OUT):
            observed["family"].update(
                normalize(line.split("|")[0]) for line in path.read_text(encoding="utf8").splitlines()
            )
    return observed


def normalize(value):
    return "".join(c for c in unicodedata.normalize("NFKC", value).casefold() if c.isalnum())


def main():
    documents = []
    questions = []
    gold = {}
    fact_count = 0
    span_count = 0
    alternative_count = 0
    equivalent_spans = {}
    for language, cases in (("en", EN), ("zh", ZH)):
        for ordinal, case in enumerate(cases, 1):
            ident = f"selector-{language}{ordinal:02d}"
            family, query = case["family"], case["query"]
            mode, *editions = case.get("scope", ("current",))
            assert (
                (mode in ("current", "all") and not editions)
                or (mode == "edition" and len(editions) == 1)
                or (mode == "compare" and 2 <= len(editions) <= 8)
            )
            assert all(edition and edition == edition.strip() for edition in editions)
            assert len(set(editions)) == len(editions)
            scope = {"version": 1, "mode": mode}
            if editions:
                scope["editions"] = editions
            project = ident
            current_docs = []
            for offset, (title, version, current, body, *other_language) in enumerate(case["docs"], 1):
                doc = {
                    "key": f"{ident}-d{offset}",
                    "project": project,
                    "family": family,
                    "title": title,
                    "body": body,
                    "language": other_language[0] if other_language else language,
                    "edition": version,
                    "current": current,
                }
                current_docs.append(doc)
            assert any(eligible(d, mode, editions) for d in current_docs)
            questions.append({
                "id": ident, "project": project, "family": family,
                "query": query, "language": language, "scope": scope, "scenario": case["scenario"],
            })
            documents.extend(current_docs)
            facts = []
            required = set()
            for claim, keys in case.get("facts", []):
                assert claim.strip() and keys
                spans = []
                for position, quoted in keys:
                    document = current_docs[position]
                    assert eligible(document, mode, editions), (ident, document["key"])
                    spans.append(locate(document, quoted))
                    required.add(document["key"])
                facts.append({"claim": claim, "spans": spans})
                span_count += len(spans)
            fact_count += len(facts)
            equivalent = {}
            for canonical, alt, verifying_quote in case.get("equivalent", []):
                d1, d2 = current_docs[canonical], current_docs[alt]
                assert d1["key"] in required and d2["key"] not in required
                assert (d1["edition"], d1["current"]) == (d2["edition"], d2["current"])
                assert eligible(d2, mode, editions)
                equivalent_spans.setdefault(ident, {}).setdefault(d1["key"], []).append(locate(d2, verifying_quote))
                equivalent.setdefault(d1["key"], []).append(d2["key"])
                alternative_count += 1
            missing = case.get("missing", [])
            assert bool(facts) != bool(missing)
            gold[ident] = {
                "status": "sufficient" if facts else "insufficient",
                "required": sorted(required),
                "equivalent": equivalent,
                "facts": facts,
                "missing": missing,
            }

    assert len(questions) == len(gold) == 40
    assert len({q["family"] for q in questions}) == 40
    assert len({d["key"] for d in documents}) == len(documents)
    assert len({d["body"] for d in documents}) == len(documents)
    counts = Counter((q["language"], gold[q["id"]]["status"]) for q in questions)
    assert all(counts[lang, "sufficient"] == 14 and counts[lang, "insufficient"] == 6 for lang in ("en", "zh"))

    historical = historical_values()
    for group, records in (("family", questions), ("query", questions), ("body", documents)):
        normalized = {normalize(row[group]) for row in records}
        assert len(normalized) == len(records) and "" not in normalized, group
        assert normalized.isdisjoint(historical[group]), group
    sealed = {
        "public.json": dump("public.json", {"documents": documents, "questions": questions}),
        "gold.json": dump("gold.json", gold),
        "equivalent-spans.json": dump("equivalent-spans.json", equivalent_spans),
        "build.py": hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
    }
    dump("SEALED.json", {
        "protocol": "context-selection-holdout@1",
        "files": sealed,
        "counts": {
            "questions": len(questions),
            "families": len({q["family"] for q in questions}),
            "documents": len(documents),
            "en": {"sufficient": counts["en", "sufficient"], "insufficient": counts["en", "insufficient"]},
            "zh": {"sufficient": counts["zh", "sufficient"], "insufficient": counts["zh", "insufficient"]},
            "facts": fact_count,
            "span_bindings": span_count,
            "equivalent_documents": alternative_count,
        },
        "archived_strings_checked": {group: len(values) for group, values in historical.items()},
        "offsets": "zero-based UTF-8 start inclusive, end exclusive",
        "validation": "authored quotes uniquely matched to in-scope body bytes; only independent new synthetic document families; no model run",
    })
    print(f"Sealed {len(questions)} questions, {len(documents)} documents, {fact_count} facts, "
          f"{span_count} verified byte spans and {alternative_count} alternatives.")


if __name__ == "__main__":
    main()
