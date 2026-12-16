-- DLTree schema v4: one spelling per work type. See
-- docs/design/data-model.md#work-types.

-- alias is a DLsite_Type spelling; canonical is what works.work_type stores.
-- A canonical value is never an alias. A spelling that is not listed is stored
-- as it is.
CREATE TABLE work_type_aliases (
    alias TEXT PRIMARY KEY,
    canonical TEXT NOT NULL
) WITHOUT ROWID;

INSERT INTO work_type_aliases (alias, canonical) VALUES
    ('ボイス・ASMR', '音声·ASMR'),
    ('ボイス·ASMR', '音声·ASMR'),
    ('音声・ASMR', '音声·ASMR'),
    ('聲音·ASMR', '音声·ASMR'),
    ('聲音・ASMR', '音声·ASMR'),
    ('動画', '视频'),
    ('动画', '视频'),
    ('動畫', '视频'),
    ('視頻', '视频'),
    ('影片', '视频'),
    ('動画·AI', '视频'),
    ('動画・AI', '视频'),
    ('ロールプレイング', '角色扮演'),
    ('シミュレーション', '模拟'),
    ('模擬', '模拟'),
    ('アドベンチャー', '冒险'),
    ('冒險', '冒险'),
    ('CG', 'CG·插画'),
    ('CG・イラスト', 'CG·插画'),
    ('CG·イラスト', 'CG·插画'),
    ('CG・插画', 'CG·插画'),
    ('CG·插畫', 'CG·插画'),
    ('CG・插畫', 'CG·插画'),
    ('アクション', '动作'),
    ('動作', '动作'),
    ('デジタルノベル', '电子小说'),
    ('電子小說', '电子小说'),
    ('數位小說', '电子小说'),
    ('音声漫画', '有声漫画'),
    ('音聲漫畫', '有声漫画'),
    ('有聲漫畫', '有声漫画'),
    ('ボイスコミック', '有声漫画'),
    ('ボイコミ', '有声漫画'),
    ('音楽', '音乐'),
    ('音樂', '音乐'),
    ('その他ゲーム', '其他游戏'),
    ('其他遊戲', '其他游戏'),
    ('マンガ', '漫画'),
    ('漫畫', '漫画'),
    ('电子漫画', '漫画'),
    ('電子漫畫', '漫画'),
    ('シューティング', '射击'),
    ('射擊', '射击'),
    ('パズル', '益智'),
    ('解谜', '益智'),
    ('解謎', '益智'),
    -- 目录 is a mistranslation of テーブル (table games).
    ('テーブル', '桌游'),
    ('テーブルゲーム', '桌游'),
    ('目录', '桌游'),
    ('目錄', '桌游'),
    ('桌遊', '桌游'),
    ('音素材', '声音素材'),
    ('聲音素材', '声音素材'),
    ('画像素材', '图片素材'),
    ('圖片素材', '图片素材'),
    ('その他', '其他'),
    ('ノベル', '小说'),
    ('小說', '小说'),
    ('タイピング', '打字'),
    ('ツール／アクセサリ', '工具／装饰'),
    ('工具／裝飾', '工具／装饰');

-- The spelling the source used, so a later change to the aliases can be
-- applied again.
ALTER TABLE works ADD COLUMN work_type_raw TEXT;
UPDATE works SET work_type_raw = work_type;

-- Works stored under an alias change what the Work Index API serves, so they
-- need a new revision. A revision is an imports id, so the rewrite records
-- itself as one, and only when some listed work changes.
INSERT INTO imports (source_kind, source_name, trigger, full_sync, status, started_at, finished_at,
    updated_works, index_changed)
SELECT 'xlsx', 'Work type cleanup', 'cli', 0, 'completed',
       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
       COUNT(*), COUNT(*)
FROM works
WHERE is_deleted = 0 AND work_type IN (SELECT alias FROM work_type_aliases)
HAVING COUNT(*) > 0;

UPDATE works SET changed_revision = (SELECT MAX(id) FROM imports),
    updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
WHERE is_deleted = 0 AND work_type IN (SELECT alias FROM work_type_aliases);

-- Tombstones take the canonical spelling without moving.
UPDATE works SET work_type = (SELECT canonical FROM work_type_aliases WHERE alias = works.work_type)
WHERE work_type IN (SELECT alias FROM work_type_aliases);
