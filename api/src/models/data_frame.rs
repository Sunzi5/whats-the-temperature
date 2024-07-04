use mongodb::bson::{oid::ObjectId, DateTime};
use serde::{Deserialize, Serialize};

#[derive(Debug, Serialize, Deserialize)]
pub struct DataFrame {
    #[serde(rename = "_id", skip_serializing_if = "Option::is_none")]
    pub id: Option<ObjectId>,
    pub timestamp: DateTime,
    pub device_id: String,
    pub temperature: f64,
    pub humidity: f64,
    pub gas_ppm: f64,
}

#[derive(Debug, Serialize, Deserialize)]
pub struct DataFramePost {
    pub timestamp: Option<i64>,
    pub device_id: String,
    pub api_key: String,
    pub temperature: f64,
    pub humidity: f64,
    pub gas_ppm: f64,
}

#[derive(Debug, Serialize, Deserialize)]
pub struct DataFrameDTO {
    pub timestamp: i64,
    pub device_id: String,
    pub temperature: f64,
    pub humidity: f64,
    pub gas_ppm: f64,
}

impl From<&DataFramePost> for DataFrame {
    fn from(sample: &DataFramePost) -> Self {
        let timestamp = match sample.timestamp {
            Some(ts) => DateTime::from_millis(ts),
            None => DateTime::now(),
        };

        DataFrame {
            id: None,
            timestamp,
            device_id: sample.device_id.clone(),
            temperature: sample.temperature,
            humidity: sample.humidity,
            gas_ppm: sample.gas_ppm,
        }
    }
}

impl From<&DataFrame> for DataFrameDTO {
    fn from(sample: &DataFrame) -> Self {
        DataFrameDTO {
            timestamp: sample.timestamp.timestamp_millis(),
            device_id: sample.device_id.clone(),
            temperature: sample.temperature,
            humidity: sample.humidity,
            gas_ppm: sample.gas_ppm,
        }
    }
}
