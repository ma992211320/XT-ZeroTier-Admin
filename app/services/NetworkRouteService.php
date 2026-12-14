<?php
namespace App\Services;

class NetworkRouteService {
    public static function remove($api,$networkId,$target){
        if(!is_string($target)){throw new \InvalidArgumentException('目标网段格式不正确');}
        $target=trim($target);$parts=explode('/',$target);
        if(count($parts)!==2||!filter_var($parts[0],FILTER_VALIDATE_IP)||!ctype_digit($parts[1])||(int)$parts[1]>(str_contains($parts[0],':')?128:32)){
            throw new \InvalidArgumentException('目标网段须包含有效地址和掩码长度');
        }
        $info=$api->getNetworkInfo($networkId,true);
        if(!is_array($info)||!is_array($info['routes']??null)){throw new \RuntimeException('无法读取控制器当前路由，未提交修改');}
        $routes=$info['routes'];
        $remaining=array_values(array_filter($routes,static function($route)use($target){return ($route['target']??null)!==$target;}));
        if(count($remaining)===count($routes)){throw new \InvalidArgumentException('路由不存在或已被删除，请刷新列表');}
        // Reindex after filtering, otherwise PHP serializes non-contiguous keys as an object.
        $api->updateNetwork($networkId,['routes'=>$remaining]);
        $updated=$api->getNetworkInfo($networkId,true);
        if(!is_array($updated)||!is_array($updated['routes']??null)){throw new \RuntimeException('修改已提交，但无法读取控制器结果，请刷新确认');}
        foreach($updated['routes'] as $route){if(($route['target']??null)===$target){throw new \RuntimeException('控制器尚未删除该路由，请重试');}}
        return array_values($updated['routes']);
    }
}
