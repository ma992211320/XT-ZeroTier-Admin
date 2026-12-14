<?php
declare(strict_types=1);

namespace App\Helpers;

/**
 * 网络商品授权档位：列表、解析购买档、替换保存。
 * 模块：平台商城。节点商品无档位。
 */
class ProductTiers
{
    /**
     * @return list<array{id:int,seats:int,price:float,sort_order:int}>
     */
    public static function listForProduct($db, int $productId): array
    {
        if ($productId <= 0) {
            return [];
        }
        $rows = $db->fetchAll(
            'SELECT id, seats, price, sort_order FROM platform_product_tiers WHERE product_id = ? ORDER BY seats ASC, id ASC',
            [$productId]
        ) ?: [];
        $out = [];
        foreach ($rows as $row) {
            $out[] = [
                'id' => (int) $row['id'],
                'seats' => (int) $row['seats'],
                'price' => (float) $row['price'],
                'sort_order' => (int) ($row['sort_order'] ?? 0),
            ];
        }
        return $out;
    }

    /**
     * 给商品行挂上 tiers，并把展示价写成最低档。
     *
     * @param list<array> $products
     * @return list<array>
     */
    public static function attachToProducts($db, array $products): array
    {
        if ($products === []) {
            return [];
        }
        $ids = [];
        foreach ($products as $p) {
            if (in_array($p['product_type'] ?? '', ['network', 'exit_traffic'], true)) {
                $ids[] = (int) $p['id'];
            }
        }
        $byProduct = [];
        if ($ids !== []) {
            $placeholders = implode(',', array_fill(0, count($ids), '?'));
            $rows = $db->fetchAll(
                "SELECT id, product_id, seats, price, sort_order FROM platform_product_tiers
                 WHERE product_id IN ($placeholders) ORDER BY seats ASC, id ASC",
                $ids
            ) ?: [];
            foreach ($rows as $row) {
                $pid = (int) $row['product_id'];
                $byProduct[$pid][] = [
                    'id' => (int) $row['id'],
                    'seats' => (int) $row['seats'],
                    'price' => (float) $row['price'],
                    'sort_order' => (int) ($row['sort_order'] ?? 0),
                ];
            }
        }

        foreach ($products as $i => $p) {
            $pid = (int) $p['id'];
            $tiers = $byProduct[$pid] ?? [];
            $products[$i]['tiers'] = $tiers;
            if ($tiers !== []) {
                $min = $tiers[0]['price'];
                foreach ($tiers as $t) {
                    if ($t['price'] < $min) {
                        $min = $t['price'];
                    }
                }
                $products[$i]['price'] = $min;
            }
        }
        return $products;
    }

    /**
     * 购买时选定档位。只认后端档位表。
     *
     * @return array{id:int,seats:int,price:float}
     */
    public static function resolve($db, array $product, $tierId, $seats = 0): array
    {
        // 出口流量商品的档位里 seats 存的是每月流量（GB）
        if (!in_array($product['product_type'] ?? '', ['network', 'exit_traffic'], true)) {
            throw new \Exception('该商品没有档位');
        }
        $tiers = self::listForProduct($db, (int) $product['id']);
        if ($tiers === []) {
            throw new \Exception('该商品尚未配置档位，请联系管理员');
        }

        $tierId = (int) $tierId;
        $seats = (int) $seats;
        $hit = null;
        if ($tierId > 0) {
            foreach ($tiers as $t) {
                if ($t['id'] === $tierId) {
                    $hit = $t;
                    break;
                }
            }
            if ($hit === null) {
                throw new \Exception('授权档位无效');
            }
        } elseif ($seats > 0) {
            foreach ($tiers as $t) {
                if ($t['seats'] === $seats) {
                    $hit = $t;
                    break;
                }
            }
            if ($hit === null) {
                throw new \Exception('授权档位无效');
            }
        } elseif (count($tiers) === 1) {
            $hit = $tiers[0];
        } else {
            throw new \Exception('请选择授权档位');
        }

        return $hit;
    }

    /**
     * 用档位列表整表替换某商品的档位。
     *
     * @param list<array{seats:int,price:float}> $tiers
     */
    public static function replaceForProduct($db, int $productId, array $tiers): void
    {
        $db->execute('DELETE FROM platform_product_tiers WHERE product_id = ?', [$productId]);
        $sort = 0;
        foreach ($tiers as $t) {
            $seats = (int) ($t['seats'] ?? 0);
            $price = (float) ($t['price'] ?? 0);
            if ($seats < 1 || $price <= 0) {
                continue;
            }
            $db->execute(
                'INSERT INTO platform_product_tiers (product_id, seats, price, sort_order) VALUES (?, ?, ?, ?)',
                [$productId, $seats, $price, $sort]
            );
            $sort++;
        }
    }

    /**
     * 从表单 seats[] / prices[] 抽出有效档位，按授权数去重。
     *
     * @return list<array{seats:int,price:float}>
     */
    public static function parseForm($seats, $prices): array
    {
        $seats = is_array($seats) ? $seats : [];
        $prices = is_array($prices) ? $prices : [];
        $uniq = [];
        foreach ($seats as $i => $rawSeats) {
            $s = (int) $rawSeats;
            $p = (float) ($prices[$i] ?? 0);
            if ($s < 1 || $p <= 0) {
                continue;
            }
            $uniq[$s] = $p;
        }
        ksort($uniq);
        $out = [];
        foreach ($uniq as $s => $p) {
            $out[] = ['seats' => $s, 'price' => $p];
        }
        return $out;
    }
}
