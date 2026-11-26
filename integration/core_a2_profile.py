"""Measure peak process RSS and CPU of the isolated embedding evaluation."""
import argparse
import ctypes
import json
import os
from pathlib import Path
import platform
import runpy
import sys
import time


def run(arguments):
    start=time.perf_counter()
    cpu_start=time.process_time()
    sys.argv=[str(Path(__file__).with_name('core_a2_semantic.py')),*arguments]
    runpy.run_path(sys.argv[0],run_name='__main__')
    if os.name=="nt":
        from ctypes import wintypes
        size=ctypes.c_size_t
        class MemoryCounters(ctypes.Structure):
            _fields_=[("cb",wintypes.DWORD),("page_faults",wintypes.DWORD),
                      ("peak_rss",size),("rss",size),("quota_peak_paged",size),("quota_paged",size),
                      ("quota_peak_nonpaged",size),("quota_nonpaged",size),("pagefile",size),("peak_pagefile",size)]
        mem=MemoryCounters()
        mem.cb=ctypes.sizeof(mem)
        handle=wintypes.HANDLE(-1)
        if not ctypes.windll.psapi.GetProcessMemoryInfo(handle,ctypes.byref(mem),mem.cb):
            raise ctypes.WinError()
        rss=mem.peak_rss
    else:
        import resource
        data=resource.getrusage(resource.RUSAGE_SELF)
        rss=int(data.ru_maxrss)*(1 if sys.platform=="darwin" else 1024)
    cpu=time.process_time()-cpu_start
    return dict(peak_process_rss_bytes=rss,process_cpu_seconds=cpu,wall_seconds=time.perf_counter()-start,
                system=platform.platform(),measurement="peak of actual evaluation interpreter, includes loading and scoring")


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("--out",type=Path,required=True)
    opts,arguments=parser.parse_known_args()
    result=run(arguments)
    opts.out.write_text(json.dumps(result,indent=2)+"\n",encoding="utf8")
    print(json.dumps(result))
