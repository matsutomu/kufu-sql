-- expected_results.order_sensitive の設定
-- 正解SQLがトップレベル ORDER BY を持つ問題のみ行順を厳密採点する（デフォルト true）。
-- ORDER BY 未指定の問題は行順非依存（false）にして、利用者が ORDER BY を付けても誤判定しないようにする。

ALTER TABLE expected_results ADD COLUMN IF NOT EXISTS order_sensitive boolean NOT NULL DEFAULT true;

UPDATE expected_results SET order_sensitive = false WHERE problem_id IN (1, 2, 3, 4, 11, 12, 13, 14, 15, 20, 40, 41, 42, 46, 58);
