Sorta proxy for squadcalc.app.
Aimed to prefetch base assets on startup and refresh them regularly.
Does not prefetch HQ tiles, only does passthrough to upstream and then caches. Main reason is ratelimit and me being lazy.

Have support for modded layers. Adds new layers to map's layers list. Serves layer definition from disk.

Have metrics. Logs as well.

Does not have L1 cache yet, maybe someday.

Supports http and socks5 proxies to bypass region blocks.

Have sortof k8s distrubuted support, tho requires specific PVC setup. Tbh i did it, and only then had a thought to measure rps. Sooooo, for squadcalc thats unnecessary. You probably encounter bandwidth restrictions before reaching max rps for replica.

If sharkman reading this, im not trying to steal you backend, thats done mainly to reduce latency. 
