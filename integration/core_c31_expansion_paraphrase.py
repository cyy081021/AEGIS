"""Create the paired natural-phrasing fixture without changing any query or gold label."""
import shutil
from core_c3_packets import read, write
from core_c31_expansion import FIXTURES, hashes, verify

DESTINATION = FIXTURES.with_name("core_c31_expansion_paraphrased")


def main():
    original = verify(FIXTURES)
    aliases = FIXTURES.with_name("core_c31_expansion_paraphrases.txt").read_text(encoding="utf8").splitlines()
    rows = (FIXTURES / "families.txt").read_text(encoding="utf8").splitlines()
    assert len(aliases) == len(rows) == original["families"]
    docs = read(FIXTURES / "documents.json")
    rewrites = []
    for doc in docs:
        identifier, kind = doc["key"].split("-")
        i = int(identifier[1:]) - 1
        mode = i % 4
        english = doc["language"] == "en"
        if kind == "now" and mode in (1,2) or kind == "old" and mode in (2,3):
            field = rows[i].split("|")[3 if english else 4]
            alias = aliases[i].split("|")[0 if english else 1]
            assert field in doc["body"] and field not in alias
        elif kind == "rule" and mode == 3:
            field = "preparation instruction" if english else "准备规定"
            alias = "instructions for the first step" if english else "开始前须知"
        else:
            continue
        doc["body"] = doc["body"].replace(field, alias)
        rewrites.append({"key":doc["key"],"original_phrase":field,"replacement_phrase":alias})
    assert len(rewrites) == 60
    DESTINATION.mkdir(exist_ok=False)
    for n in ("families.txt","questions.json","gold.json"):
        shutil.copyfile(FIXTURES/n,DESTINATION/n)
    write(DESTINATION/"documents.json",docs)
    write(DESTINATION/"rewrites.json",rewrites)
    write(DESTINATION/"SEALED.json",dict(original,files=hashes(DESTINATION),condition="paired natural wording",rewrites=len(rewrites)))


if __name__=="__main__":
    main()
