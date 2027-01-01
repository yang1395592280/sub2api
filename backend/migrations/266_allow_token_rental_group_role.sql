-- 266_allow_token_rental_group_role.sql
-- 放行 groups.group_role = 'token_rental'，修复 191 迁移中 chk_groups_group_role 仅允许 standard / self_hosted_pool 导致社区算力出租分组初始化报错的问题。

ALTER TABLE groups
    DROP CONSTRAINT IF EXISTS chk_groups_group_role;

ALTER TABLE groups
    ADD CONSTRAINT chk_groups_group_role
    CHECK (group_role IN ('standard', 'self_hosted_pool', 'token_rental'));

COMMENT ON COLUMN groups.group_role IS
    '分组角色：standard 普通业务分组，self_hosted_pool OpenAI 自建号池分组，token_rental 社区算力出租专用分组';
